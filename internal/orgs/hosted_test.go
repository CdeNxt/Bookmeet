package orgs

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/config"
)

// platformRoutes is everything a hosted account is refused: what BookMeet sets for every
// account, and the Developer and Team features that are closed to it for now.
var platformRoutes = []struct{ method, path string }{
	{"GET", "/v1/settings/email"}, {"PATCH", "/v1/settings/email"}, {"POST", "/v1/settings/email/test"},
	{"POST", "/v1/settings/email/rsvp-webhook"},
	{"GET", "/v1/settings/google"}, {"PATCH", "/v1/settings/google"},
	{"GET", "/v1/settings/zoom"}, {"PATCH", "/v1/settings/zoom"}, {"GET", "/v1/zoom/connect"},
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
		if p.method != "GET" || strings.Contains(p.path, "/x") || p.path == "/v1/zoom/connect" {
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
	if rec := w.do("PUT", "/v1/console/flags", map[string]any{"organisation": id, "flag": "agent_assistant", "on": false}, asSession(w.tenants[1].session)); rec.Code != http.StatusNotFound {
		// organisation 1's owner is not the operator in this world: the console is closed.
		t.Fatalf("console without an operator = %d", rec.Code)
	}
	w.org(1).handler.SetOperator(w.tenants[1].email)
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
