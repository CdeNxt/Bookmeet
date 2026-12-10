package orgs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/featureflag"
)

// platformRoutes is everything a hosted account is refused: what BookMeet sets for every
// account, and the Developer and Team features that are closed to it for now.
var platformRoutes = []struct{ method, path string }{
	{"GET", "/v1/settings/email"}, {"PATCH", "/v1/settings/email"}, {"POST", "/v1/settings/email/test"},
	{"POST", "/v1/settings/email/rsvp-webhook"},
	{"GET", "/v1/settings/google"}, {"PATCH", "/v1/settings/google"},
	{"GET", "/v1/settings/zoom"}, {"PATCH", "/v1/settings/zoom"},
	{"GET", "/v1/settings/livekit"}, {"PATCH", "/v1/settings/livekit"},
	{"GET", "/v1/settings/storage"}, {"PATCH", "/v1/settings/storage"},
	{"GET", "/v1/settings/stripe"}, {"PATCH", "/v1/settings/stripe"},
	{"GET", "/v1/settings/llm"}, {"PATCH", "/v1/settings/llm"}, {"POST", "/v1/settings/llm/test"},
	{"GET", "/v1/api-keys"}, {"POST", "/v1/api-keys"}, {"DELETE", "/v1/api-keys/x"},
	{"GET", "/v1/webhooks"}, {"POST", "/v1/webhooks"}, {"PATCH", "/v1/webhooks/x"},
	{"DELETE", "/v1/webhooks/x"}, {"GET", "/v1/webhooks/x/deliveries"},
	{"GET", "/v1/invites"}, {"POST", "/v1/invites"}, {"DELETE", "/v1/invites/x"}, {"POST", "/v1/invites/x/resend"},
}

// A hosted account (every organisation but the first) is refused the platform's settings,
// API keys, webhooks and invitations, by session and by API key, whatever its role. It keeps
// scheduling, its own account settings and its connected apps.
func TestHosted_platformRoutesAreRefused(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	w.org(2).handler.SetHosted(true)

	for _, p := range platformRoutes {
		for who, h := range map[string]map[string]string{"session": asSession(two.session), "API key": asKey(two.apiKey)} {
			rec := w.do(p.method, p.path, map[string]any{"name": "x", "email": "x@example.com", "enabled": true}, h)
			if rec.Code != http.StatusForbidden {
				t.Errorf("hosted owner (%s): %s %s = %d, want 403: %s", who, p.method, p.path, rec.Code, rec.Body)
			}
			if strings.Contains(rec.Body.String(), one.secret) || strings.Contains(rec.Body.String(), two.secret) {
				t.Errorf("%s %s: the refusal carries data", p.method, p.path)
			}
		}
	}
	// What it keeps.
	for _, path := range []string{
		"/v1/users/me", "/v1/event-types", "/v1/bookings", "/v1/availability-rules",
		"/v1/calendar/status", "/v1/oauth/connections", "/v1/settings/branding", "/v1/settings/assistant",
	} {
		if rec := w.do("GET", path, nil, asSession(two.session)); rec.Code != http.StatusOK {
			t.Errorf("hosted owner: GET %s = %d, want 200: %s", path, rec.Code, rec.Body)
		}
	}
	me := w.call(two, "GET", "/v1/users/me", nil)
	if me["hosted_account"] != true {
		t.Errorf("/v1/users/me does not say hosted_account: %v", me)
	}

	// The first organisation is not a hosted account: nothing changes for it.
	for _, p := range platformRoutes {
		if p.method != "GET" || strings.Contains(p.path, "/x") {
			continue
		}
		if rec := w.do(p.method, p.path, nil, asSession(one.session)); rec.Code != http.StatusOK {
			t.Errorf("first organisation: GET %s = %d, want 200: %s", p.path, rec.Code, rec.Body)
		}
	}
	if me := w.call(one, "GET", "/v1/users/me", nil); me["hosted_account"] != nil {
		t.Errorf("the first organisation is marked hosted: %v", me)
	}
}

// A hosted account's assistant runs on BookMeet's bot and BookMeet's switch (spec step 5b):
// its admin may not connect a bot of their own, remove one, or flip the switch, by session or
// by API key. The exceptions switch stays theirs. The first organisation is unchanged.
func TestHosted_assistantBotAndSwitchAreRefused(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	w.org(2).handler.SetHosted(true)
	const botKey = "123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw" // the shape BotFather gives, not a real key

	for who, h := range map[string]map[string]string{"session": asSession(two.session), "API key": asKey(two.apiKey)} {
		for _, body := range []map[string]any{
			{"telegram_bot_token": botKey}, {"telegram_bot_token": ""},
			{"enabled": true}, {"enabled": false},
			{"exceptions": true, "enabled": true},
		} {
			if rec := w.do("PATCH", "/v1/settings/assistant", body, h); rec.Code != http.StatusForbidden {
				t.Errorf("hosted owner (%s): PATCH assistant %v = %d, want 403: %s", who, body, rec.Code, rec.Body)
			}
		}
		if rec := w.do("PATCH", "/v1/settings/assistant", map[string]any{"exceptions": true}, h); rec.Code != http.StatusOK {
			t.Errorf("hosted owner (%s): PATCH assistant exceptions = %d, want 200: %s", who, rec.Code, rec.Body)
		}
	}
	var stored string
	if err := w.org(2).db.QueryRow(`SELECT telegram_bot_token_enc FROM server_settings WHERE id = 1`).Scan(&stored); err != nil || stored != "" {
		t.Errorf("hosted account has a stored bot key (%v)", err)
	}

	// The first organisation still runs its own bot and switch: reaching the handler is
	// enough here (switching on without a bot is refused with 400, not 403).
	if rec := w.do("PATCH", "/v1/settings/assistant", map[string]any{"enabled": false}, asSession(one.session)); rec.Code != http.StatusOK {
		t.Errorf("first organisation: PATCH assistant enabled = %d, want 200: %s", rec.Code, rec.Body)
	}
}

// Every organisation the manager loads, other than the first, is a hosted account: the
// test world lifts that for the isolation suite, so check what the manager itself does.
func TestHosted_isWhatTheManagerSets(t *testing.T) {
	w := newWorld(t)
	id, err := Create(t.Context(), w.central, &w.cfg, w.secrets, "Later",
		Owner{Name: "Later Owner", Email: "later@example.com", Password: "correct-horse-battery-3"}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	w.m.Reload(t.Context())
	later := &tenant{id: id}
	if err := w.org(id).db.QueryRow(`SELECT id FROM users`).Scan(&later.userID); err != nil {
		t.Fatal(err)
	}
	later.session, later.apiKey = w.signIn(later)
	for _, p := range []struct{ method, path string }{{"GET", "/v1/settings/llm"}, {"POST", "/v1/api-keys"}, {"POST", "/v1/invites"}} {
		if rec := w.do(p.method, p.path, map[string]any{"name": "x"}, asSession(later.session)); rec.Code != http.StatusForbidden {
			t.Errorf("a newly created organisation: %s %s = %d, want 403", p.method, p.path, rec.Code)
		}
	}
	// Personal links are on from the first day: the assistant switch follows the
	// operator's flag, with no AI model and no switch of the account's own.
	out := w.call(later, "GET", "/v1/settings/assistant", nil)
	if out["enabled"] != true || out["ai_active"] != false {
		t.Errorf("new organisation: assistant enabled=%v ai_active=%v, want true and false", out["enabled"], out["ai_active"])
	}
	// The console is not in the customer app: organisation 1's owner cannot switch it there.
	if rec := w.do("PUT", "/v1/console/flags", map[string]any{"organisation": id, "flag": "agent_assistant", "on": false}, asSession(w.tenants[1].session)); rec.Code != http.StatusNotFound {
		t.Fatalf("the console inside the customer app = %d, want 404", rec.Code)
	}
	w.openConsole()
	w.setConsoleFlag(w.tenants[1], id, "agent_assistant", false)
	if out := w.call(later, "GET", "/v1/settings/assistant", nil); out["enabled"] != false {
		t.Errorf("assistant switched off for the account by the operator, still enabled: %v", out["enabled"])
	}
}

// A hosted account cannot see the Google app's settings, yet connects a Google Calendar
// through BookMeet's own Google app: Connect sends its owner to Google with the service's
// client and comes back to the service's one registered address.
func TestHosted_connectsGoogleCalendarThroughThePlatformsApp(t *testing.T) {
	w := newWorldWith(t, func(c *config.Config) {
		c.GoogleClientID, c.GoogleClientSecret = "platform-google-client", "platform-google-secret"
	})
	two := w.tenants[2]
	w.org(2).handler.SetHosted(true)
	// Pro: the fixture already has a calendar, and the plan's limit is not what this tries
	// (plans_test.go).
	w.setPlan(two.id, "pro")

	if rec := w.do("GET", "/v1/settings/google", nil, asSession(two.session)); rec.Code != http.StatusForbidden {
		t.Fatalf("hosted owner reads the Google app's settings: %d", rec.Code)
	}
	status := w.do("GET", "/v1/calendar/status", nil, asSession(two.session))
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), "google") {
		t.Fatalf("calendar status does not offer Google: %d %s", status.Code, status.Body)
	}
	if strings.Contains(status.Body.String(), "platform-google-secret") {
		t.Fatal("calendar status carries the Google app's secret")
	}
	rec := w.do("GET", "/v1/calendar/connect?provider=google", nil, asSession(two.session))
	to, err := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || err != nil {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	q := to.Query()
	if to.Host != "accounts.google.com" || q.Get("client_id") != "platform-google-client" ||
		q.Get("redirect_uri") != w.cfg.BaseURL+"/v1/calendar/callback" || q.Get("state") == "" {
		t.Errorf("connect goes to %s", to.Redacted())
	}
	// Coming back, the state routes to this organisation and nobody else's browser finishes it.
	back := "/v1/calendar/callback?code=x&state=" + url.QueryEscape(q.Get("state"))
	if rec := w.do("GET", back, nil, asSession(w.tenants[1].session)); rec.Code != http.StatusForbidden {
		t.Errorf("another organisation's owner finishing the connection: %d", rec.Code)
	}
}

// Spec E3. A hosted account connects Zoom through BookMeet's own Zoom app, as it does
// Google, once the operator has switched `zoom` on for it; until then there is no Zoom.
func TestHosted_connectsZoomThroughThePlatformsAppBehindItsFlag(t *testing.T) {
	w := newWorldWith(t, func(c *config.Config) {
		c.ZoomClientID, c.ZoomClientSecret = "platform-zoom-client", "platform-zoom-secret"
	})
	two := w.tenants[2]
	w.org(2).handler.SetHosted(true)

	// Flag off (what a new account gets): no Zoom anywhere.
	if rec := w.do("GET", "/v1/zoom/connect", nil, asSession(two.session)); rec.Code != http.StatusNotImplemented {
		t.Fatalf("connect with the flag off: %d", rec.Code)
	}
	if out := w.call(two, "GET", "/v1/zoom/status", nil); out["configured"] != false {
		t.Fatalf("status with the flag off: %v", out)
	}

	if err := w.m.setFlag(context.Background(), two.id, featureflag.Zoom, true, "test"); err != nil {
		t.Fatal(err)
	}
	if out := w.call(two, "GET", "/v1/zoom/status", nil); out["configured"] != true || out["connected"] != false {
		t.Fatalf("status with the flag on: %v", out)
	}
	rec := w.do("GET", "/v1/zoom/connect", nil, asSession(two.session))
	to, err := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || err != nil {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	q := to.Query()
	if to.Host != "zoom.us" || q.Get("client_id") != "platform-zoom-client" ||
		q.Get("redirect_uri") != w.cfg.BaseURL+"/v1/zoom/callback" || q.Get("state") == "" {
		t.Errorf("connect goes to %s", to.Redacted())
	}
	if strings.Contains(rec.Header().Get("Location")+rec.Body.String(), "platform-zoom-secret") {
		t.Fatal("connect carries the Zoom app's secret")
	}
	// The app's keys stay out of a hosted account's reach.
	if rec := w.do("GET", "/v1/settings/zoom", nil, asSession(two.session)); rec.Code != http.StatusForbidden {
		t.Errorf("hosted owner reads the Zoom app's settings: %d", rec.Code)
	}
	// Coming back, nobody else's browser finishes it.
	back := "/v1/zoom/callback?code=x&state=" + url.QueryEscape(q.Get("state"))
	if rec := w.do("GET", back, nil, asSession(w.tenants[1].session)); rec.Code != http.StatusForbidden {
		t.Errorf("another organisation's owner finishing the connection: %d", rec.Code)
	}
}

// Spec E3. Zoom's removal notice reaches one address and names only a Zoom user: that
// person's connection goes in every organisation they connected in, and nobody else's.
func TestZoomRemovalNoticeReachesEveryOrganisationAndOnlyThatPerson(t *testing.T) {
	const token = "zoom-secret-token-for-test"
	w := newWorldWith(t, func(c *config.Config) {
		c.ZoomClientID, c.ZoomClientSecret = "platform-zoom-client", "platform-zoom-secret"
		c.ZoomSecretToken = token
	})
	one, two := w.tenants[1], w.tenants[2]
	w.exec(1, `INSERT INTO zoom_connections (user_id, access_token_enc, zoom_user_id) VALUES (?, 'x', 'Z-leaving')`, one.userID)
	w.exec(2, `INSERT INTO zoom_connections (user_id, access_token_enc, zoom_user_id) VALUES (?, 'x', 'Z-leaving')`, two.userID)
	count := func(org int64) (n int) {
		t.Helper()
		if err := w.org(org).db.QueryRow(`SELECT COUNT(*) FROM zoom_connections`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	send := func(body, key string) int {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write([]byte("v0:" + ts + ":" + body))
		return w.do("POST", "/v1/zoom/deauthorized", body, map[string]string{
			"x-zm-request-timestamp": ts, "x-zm-signature": "v0=" + hex.EncodeToString(mac.Sum(nil)),
		}).Code
	}

	// Someone else's Zoom user, and a forged notice: nothing goes.
	if code := send(`{"event":"app_deauthorized","payload":{"user_id":"Z-someone-else"}}`, token); code != http.StatusOK {
		t.Fatalf("notice for an unknown Zoom user: %d", code)
	}
	if code := send(`{"event":"app_deauthorized","payload":{"user_id":"Z-leaving"}}`, "not-zooms-token"); code != http.StatusUnauthorized {
		t.Fatalf("forged notice: %d", code)
	}
	if count(1) != 1 || count(2) != 1 {
		t.Fatalf("a notice that was not theirs removed a connection: %d and %d left", count(1), count(2))
	}

	before := w.snapshot(2, "zoom_connections")
	if code := send(`{"event":"app_deauthorized","payload":{"user_id":"Z-leaving"}}`, token); code != http.StatusOK {
		t.Fatalf("signed notice: %d", code)
	}
	if count(1) != 0 || count(2) != 0 {
		t.Fatalf("after the notice: %d and %d connections left; want none in either organisation", count(1), count(2))
	}
	if diff := changed(before, w.snapshot(2, "zoom_connections")); len(diff) > 0 {
		t.Errorf("the notice changed more than the Zoom connection in organisation 2: %v", diff)
	}
}
