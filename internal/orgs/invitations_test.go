package orgs

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/handler"
)

func asForm(cookie string) map[string]string {
	h := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	if cookie != "" {
		h["Cookie"] = cookie
	}
	return h
}

// invite makes an invitation as the operator and returns the path of its link.
func invite(t *testing.T, w *world, one *tenant, name, email string) (path string, id int64) {
	t.Helper()
	rec := w.do("POST", "/v1/console/invitations", map[string]any{"name": name, "email": email}, asSession(one.session))
	if rec.Code != http.StatusOK {
		t.Fatalf("invite = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Link        string              `json:"link"`
		Invitations []consoleInvitation `json:"invitations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Invitations) == 0 {
		t.Fatalf("invite answer: %v %s", err, rec.Body)
	}
	u, err := url.Parse(out.Link)
	if err != nil || !strings.HasPrefix(u.Path, "/join/") {
		t.Fatalf("link %q", out.Link)
	}
	return u.Path, out.Invitations[0].ID
}

func TestInvitation_createsThePersonsOwnAccount(t *testing.T) {
	w, one, two := consoleWorld(t)
	path, id := invite(t, w, one, "Carol Friend", "Carol@Example.com")

	// Only the hash of the link is kept.
	token := strings.TrimPrefix(path, "/join/")
	var stored string
	if err := w.central.QueryRow(`SELECT token_hash FROM account_invitations WHERE id = ?`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == token || stored != tokenHash(token) {
		t.Fatalf("the link's token is stored as %q", stored)
	}
	if rec := w.do("GET", "/v1/console/invitations", nil, asSession(one.session)); strings.Contains(rec.Body.String(), token) {
		t.Fatal("the list gives the link away again")
	}

	page := w.do("GET", path, nil, nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "carol@example.com") {
		t.Fatalf("join page = %d %s", page.Code, page.Body)
	}
	if page.Header().Get("Referrer-Policy") != "no-referrer" || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("join page headers: %v", page.Header())
	}
	if strings.Contains(page.Body.String(), one.secret) || strings.Contains(page.Body.String(), two.secret) {
		t.Fatal("join page shows another organisation's data")
	}

	// A weak password is refused and the invitation is still there.
	weak := w.do("POST", path, "name=Carol&password=short", asForm(""))
	if weak.Code != http.StatusBadRequest {
		t.Fatalf("weak password = %d", weak.Code)
	}

	// The address in the form is ignored: the account gets the invited address.
	body := url.Values{"name": {"Carol F"}, "account": {"Carol's Studio"}, "password": {"carol-long-password-1"},
		"timezone": {"Europe/London"}, "email": {"mallory@example.com"}}.Encode()
	made := w.do("POST", path, body, asForm(""))
	if made.Code != http.StatusOK || !strings.Contains(made.Body.String(), "Your account is ready") {
		t.Fatalf("join = %d %s", made.Code, made.Body)
	}
	if made.Header().Get("Set-Cookie") != "" {
		t.Fatal("joining signed the browser in")
	}

	var org int64
	var used string
	if err := w.central.QueryRow(`SELECT org_id, used_at FROM account_invitations WHERE id = ?`, id).Scan(&org, &used); err != nil {
		t.Fatal(err)
	}
	if org != 3 || used == "" {
		t.Fatalf("invitation: organisation %d, used %q", org, used)
	}
	o := w.org(3)
	if o == nil {
		t.Fatal("the new organisation is not being served")
	}
	var email, name, zone string
	var owner, users int
	if err := o.db.QueryRow(`SELECT email, name, iana_timezone, is_owner, (SELECT COUNT(*) FROM users) FROM users`).
		Scan(&email, &name, &zone, &owner, &users); err != nil {
		t.Fatal(err)
	}
	if email != "carol@example.com" || name != "Carol F" || zone != "Europe/London" || owner != 1 || users != 1 {
		t.Fatalf("owner: %q %q %q owner=%d users=%d", email, name, zone, owner, users)
	}
	var orgName string
	if err := w.central.QueryRow(`SELECT name FROM organisations WHERE id = 3`).Scan(&orgName); err != nil || orgName != "Carol's Studio" {
		t.Fatalf("organisation name %q (%v)", orgName, err)
	}

	// She signs in, and sees her own empty account and nobody else's.
	in := w.do("POST", "/v1/auth/login/email", map[string]any{"email": "carol@example.com", "password": "carol-long-password-1"}, nil)
	if in.Code != http.StatusOK {
		t.Fatalf("sign in = %d %s", in.Code, in.Body)
	}
	session := cookieOf(in, handler.SessionCookieName)
	if session == "" {
		t.Fatal("signing in set no session")
	}
	for _, p := range []string{"/v1/event-types", "/v1/bookings", "/v1/users/me"} {
		rec := w.do("GET", p, nil, asSession(session))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s as the new owner = %d %s", p, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), one.secret) || strings.Contains(rec.Body.String(), two.secret) {
			t.Fatalf("GET %s shows another organisation's data", p)
		}
	}
	// A new account is a hosted one, not the operator, and has no console.
	if rec := w.do("GET", "/v1/console/organisations", nil, asSession(session)); rec.Code != http.StatusNotFound {
		t.Fatalf("the new owner reached the console: %d", rec.Code)
	}

	// The link works once.
	again := w.do("POST", path, body, asForm(""))
	if again.Code != http.StatusNotFound {
		t.Fatalf("second use = %d", again.Code)
	}
	if rec := w.do("GET", path, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("used link still opens: %d", rec.Code)
	}
	var count int
	if err := w.central.QueryRow(`SELECT COUNT(*) FROM organisations`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("%d organisations (%v)", count, err)
	}

	// And nobody is invited to an address that already has an account.
	rec := w.do("POST", "/v1/console/invitations", map[string]any{"name": "Carol again", "email": "carol@example.com"}, asSession(one.session))
	if rec.Code != http.StatusConflict {
		t.Fatalf("inviting an existing address = %d %s", rec.Code, rec.Body)
	}
}

func TestInvitation_withdrawnExpiredAndUnknownLinksDoNothing(t *testing.T) {
	w, one, _ := consoleWorld(t)
	body := url.Values{"name": {"Dan"}, "password": {"dan-long-password-1"}}.Encode()
	dead := func(what, path string) {
		t.Helper()
		if rec := w.do("GET", path, nil, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: GET = %d", what, rec.Code)
		}
		if rec := w.do("POST", path, body, asForm("")); rec.Code != http.StatusNotFound {
			t.Errorf("%s: POST = %d", what, rec.Code)
		}
	}

	withdrawn, id := invite(t, w, one, "Dan", "dan@example.com")
	if rec := w.do("POST", "/v1/console/invitations/withdraw", map[string]any{"id": id}, asSession(one.session)); rec.Code != http.StatusOK {
		t.Fatalf("withdraw = %d %s", rec.Code, rec.Body)
	}
	if rec := w.do("POST", "/v1/console/invitations/withdraw", map[string]any{"id": id}, asSession(one.session)); rec.Code != http.StatusConflict {
		t.Fatalf("withdrawing twice = %d", rec.Code)
	}
	dead("withdrawn", withdrawn)

	expired, id := invite(t, w, one, "Erin", "erin@example.com")
	if _, err := w.central.Exec(`UPDATE account_invitations SET expires_at = ? WHERE id = ?`,
		time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), id); err != nil {
		t.Fatal(err)
	}
	dead("expired", expired)

	dead("unknown", "/join/"+strings.Repeat("A", 43))
	dead("short", "/join/abc")

	var count int
	if err := w.central.QueryRow(`SELECT COUNT(*) FROM organisations`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("%d organisations after dead links (%v)", count, err)
	}
	rec := w.do("GET", "/v1/console/invitations", nil, asSession(one.session))
	for _, want := range []string{`"withdrawn"`, `"expired"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("list lacks %s: %s", want, rec.Body)
		}
	}
}

// An address that gained an account after the invitation was made cannot be given a
// second one by it.
func TestInvitation_refusedOnceTheAddressHasAnAccount(t *testing.T) {
	w, one, two := consoleWorld(t)
	path, _ := invite(t, w, one, "Fay", "fay@example.com")
	w.exec(two.id, `INSERT INTO users (id, email, name, iana_timezone) VALUES ('fay', 'fay@example.com', 'Fay', 'UTC')`)
	body := url.Values{"name": {"Fay"}, "password": {"fay-long-password-1"}}.Encode()
	if rec := w.do("POST", path, body, asForm("")); rec.Code != http.StatusConflict {
		t.Fatalf("join = %d %s", rec.Code, rec.Body)
	}
	var count int
	if err := w.central.QueryRow(`SELECT COUNT(*) FROM organisations`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("%d organisations (%v)", count, err)
	}
}
