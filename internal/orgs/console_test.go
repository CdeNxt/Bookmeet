package orgs

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/uid"
)

func cookieOf(rec *httptest.ResponseRecorder, name string) string {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func cookies(pairs ...string) map[string]string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, pairs[i]+"="+pairs[i+1])
	}
	return map[string]string{"Cookie": strings.Join(parts, "; ")}
}

// consoleWorld is the two-organisation world with organisation 1's owner as the operator.
func consoleWorld(t *testing.T) (*world, *tenant, *tenant) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	w.org(1).handler.SetOperator(one.email)
	return w, one, two
}

var consolePaths = []struct{ method, path string }{
	{"GET", "/v1/console/organisations"},
	{"GET", "/v1/console/support/log"},
	{"POST", "/v1/console/support"},
	{"GET", "/v1/console/flags"},
	{"PUT", "/v1/console/flags"},
	{"GET", "/v1/console/invitations"},
	{"POST", "/v1/console/invitations"},
	{"POST", "/v1/console/invitations/withdraw"},
}

func TestConsole_refusesEveryoneButTheOperator(t *testing.T) {
	w, one, two := consoleWorld(t)
	body := map[string]any{"organisation": 1, "user_id": one.userID}
	refused := func(who string, headers map[string]string) {
		t.Helper()
		for _, p := range consolePaths {
			var b any
			if p.method == "POST" {
				b = body
			}
			rec := w.do(p.method, p.path, b, headers)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: %s %s = %d, want 404: %s", who, p.method, p.path, rec.Code, rec.Body)
			}
			if strings.Contains(rec.Body.String(), one.secret) || strings.Contains(rec.Body.String(), two.secret) {
				t.Errorf("%s: %s %s leaked data", who, p.method, p.path)
			}
		}
	}
	refused("nobody", nil)
	refused("another organisation's owner", asSession(two.session))
	refused("another organisation's key", asKey(two.apiKey))
	// The operator's own API key is an agent's way in, not the operator at the console.
	refused("the operator's API key", asKey(one.apiKey))

	// An admin of organisation 1 who is not the configured operator.
	w.org(1).handler.SetOperator("someone-else@example.com")
	refused("organisation 1's owner when not the operator", asSession(one.session))
	w.org(1).handler.SetOperator("")
	refused("anyone when no operator is configured", asSession(one.session))

	var n int
	if err := w.central.QueryRow(`SELECT COUNT(*) FROM support_log`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("support log has %d rows after refusals (%v)", n, err)
	}
}

func TestConsole_listsEveryOrganisation(t *testing.T) {
	w, one, two := consoleWorld(t)
	rec := w.do("GET", "/v1/console/organisations", nil, asSession(one.session))
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Organisations []struct {
			ID      int64
			Name    string
			Members int
			Owner   *handler.SupportUser
			Users   []handler.SupportUser
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Organisations) != 2 {
		t.Fatalf("got %d organisations, want 2", len(out.Organisations))
	}
	second := out.Organisations[1]
	if second.ID != 2 || second.Name != "Bravo" || second.Owner == nil || second.Owner.Email != two.email || second.Members < 1 {
		t.Fatalf("organisation 2 listed as %+v", second)
	}
}

func TestConsole_signInAsAndReturn(t *testing.T) {
	w, one, two := consoleWorld(t)

	rec := w.do("POST", "/v1/console/support", map[string]any{"organisation": 2, "user_id": two.userID}, asSession(one.session))
	if rec.Code != http.StatusOK {
		t.Fatalf("sign in as = %d %s", rec.Code, rec.Body)
	}
	support, kept := cookieOf(rec, handler.SessionCookieName), cookieOf(rec, operatorCookie)
	if support == "" || support == one.session || kept != one.session {
		t.Fatalf("cookies after sign in as: session %q, kept %q", support, kept)
	}

	// The operator now sees organisation 2 as its owner, with the banner's details.
	me := w.do("GET", "/v1/users/me", nil, asSession(support))
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), two.email) {
		t.Fatalf("me as the user = %d %s", me.Code, me.Body)
	}
	var who struct {
		Support  map[string]string `json:"support"`
		Operator bool              `json:"operator"`
	}
	_ = json.Unmarshal(me.Body.Bytes(), &who)
	if who.Support["by"] != one.email || who.Support["organisation"] != "Bravo" || who.Operator {
		t.Fatalf("support details = %+v operator %v", who.Support, who.Operator)
	}

	// It is that organisation's session and nothing more: the console itself, and the
	// other organisation's data, are out of reach with it.
	for _, p := range consolePaths {
		if got := w.do(p.method, p.path, map[string]any{"organisation": 1, "user_id": one.userID}, asSession(support)); got.Code != http.StatusNotFound {
			t.Errorf("support session reached %s %s: %d", p.method, p.path, got.Code)
		}
	}
	list := w.do("GET", "/v1/event-types", nil, asSession(support))
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), one.secret) || !strings.Contains(list.Body.String(), two.slug) {
		t.Fatalf("event types as the user = %d %s", list.Code, list.Body)
	}

	// Nothing that outlives the session or leaves the web admin.
	for _, p := range []struct{ method, path string }{
		{"POST", "/v1/api-keys"},
		{"POST", "/v1/users/me/password"},
		{"POST", "/v1/settings/assistant/telegram/link"},
		{"POST", "/v1/auth/sessions/revoke-all"},
		{"POST", "/v1/users/" + two.userID + "/transfer-ownership"},
		{"POST", "/v1/invites"},
		{"PATCH", "/v1/users/" + two.userID + "/role"},
		{"POST", "/v1/webhooks"},
		{"PATCH", "/v1/settings/email"},
		{"PATCH", "/v1/settings/storage"},
		{"PATCH", "/v1/settings/assistant"},
		{"POST", "/v1/calendar/caldav/connect"},
		{"POST", "/v1/users/" + two.userID + "/restore"},
		// A link's address outlives the hour; AI apps and Telegram are the person's own
		// (review note 17.6).
		{"GET", "/v1/personal-links/any/url"},
		{"DELETE", "/v1/oauth/connections/any"},
		{"DELETE", "/v1/settings/assistant/telegram/link"},
		// Which links a person sees is their own saved choice; a support session only looks.
		{"PUT", "/v1/personal-links/view"},
		// Which bookings a person sees is their own saved choice too.
		{"PUT", "/v1/bookings/view"},
		// A person's Zoom is their own (review note 27).
		{"GET", "/v1/zoom/connect"},
		{"DELETE", "/v1/zoom"},
	} {
		if got := w.do(p.method, p.path, map[string]any{"name": "x"}, asSession(support)); got.Code != http.StatusForbidden {
			t.Errorf("support session: %s %s = %d, want 403: %s", p.method, p.path, got.Code, got.Body)
		}
	}
	// Connecting an AI app asks for the person's own browser session.
	if got := w.do("GET", "/oauth/authorize?response_type=code&client_id=x&redirect_uri=http://localhost/cb", nil, asSession(support)); got.Code == http.StatusOK && strings.Contains(got.Body.String(), two.email) {
		t.Errorf("support session was offered the AI-app consent page as the user")
	}

	var started, ended string
	if err := w.central.QueryRow(`SELECT started_at, ended_at FROM support_log WHERE operator = ? AND org_id = 2 AND user_id = ?`,
		one.email, two.userID).Scan(&started, &ended); err != nil || started == "" || ended != "" {
		t.Fatalf("log after start: started %q ended %q (%v)", started, ended, err)
	}

	back := w.do("POST", "/v1/console/support/end", nil, cookies(handler.SessionCookieName, support, operatorCookie, kept))
	if back.Code != http.StatusOK || cookieOf(back, handler.SessionCookieName) != one.session {
		t.Fatalf("return = %d %s, session cookie %q", back.Code, back.Body, cookieOf(back, handler.SessionCookieName))
	}
	if got := w.do("GET", "/v1/users/me", nil, asSession(support)); got.Code != http.StatusUnauthorized {
		t.Fatalf("the support session still works after Return: %d", got.Code)
	}
	if err := w.central.QueryRow(`SELECT ended_at FROM support_log WHERE org_id = 2`).Scan(&ended); err != nil || ended == "" {
		t.Fatalf("log after return: ended %q (%v)", ended, err)
	}
	log := w.do("GET", "/v1/console/support/log", nil, asSession(one.session))
	if log.Code != http.StatusOK || !strings.Contains(log.Body.String(), `"how":"returned"`) || !strings.Contains(log.Body.String(), two.email) {
		t.Fatalf("log = %d %s", log.Code, log.Body)
	}
}

func TestConsole_signInAsEndsAfterAnHour(t *testing.T) {
	w, one, two := consoleWorld(t)
	rec := w.do("POST", "/v1/console/support", map[string]any{"organisation": 2, "user_id": two.userID}, asSession(one.session))
	support := cookieOf(rec, handler.SessionCookieName)
	if rec.Code != http.StatusOK || support == "" {
		t.Fatalf("sign in as = %d %s", rec.Code, rec.Body)
	}
	var expires string
	if err := w.org(2).db.QueryRow(`SELECT expires_at FROM sessions WHERE id = ?`, support).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, expires)
	if left := time.Until(at); err != nil || left > 60*time.Minute || left < 59*time.Minute {
		t.Fatalf("support session expires %q (%v left), want 60 minutes", expires, left)
	}
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	w.exec(2, `UPDATE sessions SET expires_at = ? WHERE id = ?`, past, support)
	if _, err := w.central.Exec(`UPDATE support_log SET expires_at = ?`, past); err != nil {
		t.Fatal(err)
	}
	if got := w.do("GET", "/v1/users/me", nil, asSession(support)); got.Code != http.StatusUnauthorized {
		t.Fatalf("an expired support session still works: %d", got.Code)
	}
	log := w.do("GET", "/v1/console/support/log", nil, asSession(one.session))
	if !strings.Contains(log.Body.String(), `"how":"expired"`) {
		t.Fatalf("log does not show the session as expired: %s", log.Body)
	}
	// The operator can still get back to their own account.
	back := w.do("POST", "/v1/console/support/end", nil, cookies(handler.SessionCookieName, support, operatorCookie, one.session))
	if back.Code != http.StatusOK || cookieOf(back, handler.SessionCookieName) != one.session {
		t.Fatalf("return after expiry = %d %s", back.Code, back.Body)
	}
}

// Signing out, or the person revoking their sessions, ends a "Sign in as" session too, and
// the log says when.
func TestConsole_signingOutIsLogged(t *testing.T) {
	w, one, two := consoleWorld(t)
	ended := func() string {
		var at string
		if err := w.central.QueryRow(`SELECT ended_at FROM support_log ORDER BY id DESC LIMIT 1`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	start := func() string {
		rec := w.do("POST", "/v1/console/support", map[string]any{"organisation": 2, "user_id": two.userID}, asSession(one.session))
		s := cookieOf(rec, handler.SessionCookieName)
		if rec.Code != http.StatusOK || s == "" {
			t.Fatalf("sign in as = %d %s", rec.Code, rec.Body)
		}
		return s
	}
	support := start()
	w.do("POST", "/v1/auth/logout", nil, asSession(support))
	if got := w.do("GET", "/v1/users/me", nil, asSession(support)); got.Code != http.StatusUnauthorized {
		t.Fatalf("signed out, the support session still works: %d", got.Code)
	}
	if ended() == "" {
		t.Fatal("signing out of a support session left no end in the log")
	}
	support = start()
	if rec := w.do("POST", "/v1/auth/sessions/revoke-all", nil, asSession(two.session)); rec.Code != http.StatusOK {
		t.Fatalf("revoke-all = %d %s", rec.Code, rec.Body)
	}
	if got := w.do("GET", "/v1/users/me", nil, asSession(support)); got.Code != http.StatusUnauthorized {
		t.Fatalf("the person revoked their sessions, the support session still works: %d", got.Code)
	}
	if ended() == "" {
		t.Fatal("revoking sessions left no end in the log")
	}
}

// However a "Sign in as" session is ended, the log says when: also when the person changes
// their password, an admin sets it for them, or they reset it from the emailed link. Before,
// those three left the log saying "expired" an hour later. (Review note 17.6.)
func TestConsole_aPasswordChangeEndsTheSupportSessionInTheLog(t *testing.T) {
	w, one, two := consoleWorld(t)
	member := uid.New()
	w.exec(2, `INSERT INTO users (id, email, name, iana_timezone) VALUES (?, 'member@beta.example', 'Beta Member', 'UTC')`, member)
	w.exec(2, `INSERT INTO password_reset_tokens (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		fmt.Sprintf("%x", sha256.Sum256([]byte("reset-token-for-two"))), two.userID, time.Now().UTC().Add(time.Hour).Format(time.RFC3339))

	for _, c := range []struct {
		name   string
		as     string // whose account the operator is signed in to
		change func() *httptest.ResponseRecorder
	}{
		{"the person changes their own password", two.userID, func() *httptest.ResponseRecorder {
			return w.do("POST", "/v1/users/me/password", map[string]any{"current_password": two.password, "new_password": "a-new-password-1"}, asSession(two.session))
		}},
		{"an admin sets the person's password", member, func() *httptest.ResponseRecorder {
			return w.do("POST", "/v1/users/"+member+"/password", map[string]any{"password": "set-by-the-admin-1"}, asSession(two.session))
		}},
		{"the person resets their password from the emailed link", two.userID, func() *httptest.ResponseRecorder {
			return w.do("POST", "/v1/auth/password/reset", map[string]any{"token": "reset-token-for-two", "new_password": "a-reset-password-1"}, nil)
		}},
	} {
		rec := w.do("POST", "/v1/console/support", map[string]any{"organisation": 2, "user_id": c.as}, asSession(one.session))
		support := cookieOf(rec, handler.SessionCookieName)
		if rec.Code != http.StatusOK || support == "" {
			t.Fatalf("%s: sign in as = %d %s", c.name, rec.Code, rec.Body)
		}
		var ended string
		if err := w.central.QueryRow(`SELECT ended_at FROM support_log ORDER BY id DESC LIMIT 1`).Scan(&ended); err != nil || ended != "" {
			t.Fatalf("%s: before the change the log says ended %q (%v)", c.name, ended, err)
		}
		if rec := c.change(); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if got := w.do("GET", "/v1/users/me", nil, asSession(support)); got.Code != http.StatusUnauthorized {
			t.Errorf("%s: the support session still works: %d", c.name, got.Code)
		}
		if err := w.central.QueryRow(`SELECT ended_at FROM support_log ORDER BY id DESC LIMIT 1`).Scan(&ended); err != nil || ended == "" {
			t.Errorf("%s: the log has no end for the support session (%v)", c.name, err)
		}
	}
}

func TestConsole_returnNeedsASupportSession(t *testing.T) {
	w, one, two := consoleWorld(t)
	for who, h := range map[string]map[string]string{
		"nobody":                  nil,
		"an ordinary session":     asSession(two.session),
		"the operator's own":      asSession(one.session),
		"a made-up kept session":  cookies(handler.SessionCookieName, two.session, operatorCookie, two.session),
		"another org's as 'kept'": cookies(operatorCookie, two.session),
	} {
		rec := w.do("POST", "/v1/console/support/end", nil, h)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: Return = %d, want 404", who, rec.Code)
		}
		if got := cookieOf(rec, handler.SessionCookieName); got != "" {
			t.Errorf("%s: Return handed out a session cookie %q", who, got)
		}
	}
	// An ordinary session is never ended by Return.
	if got := w.do("GET", "/v1/users/me", nil, asSession(two.session)); got.Code != http.StatusOK {
		t.Fatalf("an ordinary session was ended by Return: %d", got.Code)
	}
	// A user cannot be chosen across organisations.
	rec := w.do("POST", "/v1/console/support", map[string]any{"organisation": 1, "user_id": two.userID}, asSession(one.session))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("signing in to organisation 1 as organisation 2's user = %d", rec.Code)
	}
}
