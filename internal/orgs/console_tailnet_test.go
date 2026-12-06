package orgs

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/server"
)

// The console's own door: internal/orgs/console_tailnet.go. Every test goes through the
// handler the loopback listener serves (Manager.ConsoleHandler), or the public one.

const doorHost = "bookmeet-console.example.ts.net"

// doorWorld is the two-organisation world with organisation 1's owner as the operator, as
// in production: the operator's Tailscale login is the address in BOOKMEET_OPERATOR_EMAIL.
// The address is written with capitals and spaces to hold the comparison to what it says.
func doorWorld(t *testing.T) (w *world, door http.Handler, one, two *tenant) {
	t.Helper()
	t.Setenv("BOOKMEET_OPERATOR_EMAIL", " Alpha@Example.com ")
	t.Setenv("BOOKMEET_CONSOLE_LOGINS", "")
	w = newWorld(t)
	return w, w.m.ConsoleHandler(), w.tenants[1], w.tenants[2]
}

// knock sends one request to the console's listener the way Tailscale Serve would: from
// the loopback address, for the tailnet host name.
func knock(h http.Handler, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://"+doorHost+path, nil)
	r.RemoteAddr = "127.0.0.1:51000"
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func asLogin(login string, more ...map[string]string) map[string]string {
	h := map[string]string{tailnetLoginHeader: login}
	for _, m := range more {
		maps.Copy(h, m)
	}
	return h
}

// ownPage is what the console's own page sends with a request that changes something.
var ownPage = map[string]string{"Origin": "https://" + doorHost, consoleWriteHeader: "1"}

// tailnetInventory is every route on the console's listener, with an address that reaches
// it. A route added to tailnetRoutes without a line here fails the build.
var tailnetInventory = map[string]string{
	"GET /{$}":                      "/",
	"GET /admin/console":            "/admin/console",
	"GET /admin/_app/":              "/admin/_app/version.json",
	"GET /admin/favicon.svg":        "/admin/favicon.svg",
	"GET /v1/console/whoami":        "/v1/console/whoami",
	"GET /v1/console/organisations": "/v1/console/organisations",
	"GET /v1/console/support/log":   "/v1/console/support/log",
}

// doorProbes is the inventory plus addresses that are not routes there at all: everyone
// who is not let in must get the same 404 for all of them.
func doorProbes() []struct{ method, path string } {
	var out []struct{ method, path string }
	for pattern, path := range tailnetInventory {
		method, _, _ := strings.Cut(pattern, " ")
		out = append(out, struct{ method, path string }{method, path})
	}
	for _, p := range []struct{ method, path string }{
		{"GET", "/admin/"}, {"GET", "/admin/login"}, {"GET", "/admin/_app/nothing.js"},
		{"GET", "/healthz"}, {"GET", "/v1/users/me"}, {"POST", "/mcp"},
		{"POST", "/v1/console/support"}, {"PUT", "/v1/console/flags"}, {"POST", "/v1/console/invitations"},
		{"DELETE", "/v1/console/organisations"}, {"OPTIONS", "/v1/console/organisations"},
	} {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b struct{ method, path string }) int {
		return strings.Compare(a.method+a.path, b.method+b.path)
	})
	return out
}

// (a) With the operator's Tailscale login, the console answers.
func TestConsoleDoor_answersTheOperator(t *testing.T) {
	_, door, one, two := doorWorld(t)
	me := asLogin("alpha@example.com")

	who := knock(door, "GET", "/v1/console/whoami", me)
	if who.Code != http.StatusOK || !strings.Contains(who.Body.String(), `"login":"alpha@example.com"`) {
		t.Fatalf("whoami = %d %s", who.Code, who.Body)
	}
	// Serve passes the login as the identity provider spells it.
	if got := knock(door, "GET", "/v1/console/whoami", asLogin(" ALPHA@example.COM ")); got.Code != http.StatusOK ||
		!strings.Contains(got.Body.String(), `"login":"alpha@example.com"`) {
		t.Fatalf("whoami with capitals = %d %s", got.Code, got.Body)
	}

	list := knock(door, "GET", "/v1/console/organisations", me)
	var out struct {
		Organisations []struct {
			ID    int64
			Name  string
			Owner *handler.SupportUser
		}
	}
	if err := json.Unmarshal(list.Body.Bytes(), &out); err != nil || list.Code != http.StatusOK {
		t.Fatalf("organisations = %d %s (%v)", list.Code, list.Body, err)
	}
	if len(out.Organisations) != 2 || out.Organisations[0].Owner == nil || out.Organisations[0].Owner.Email != one.email ||
		out.Organisations[1].Owner == nil || out.Organisations[1].Owner.Email != two.email {
		t.Fatalf("organisations listed as %+v", out.Organisations)
	}
	if log := knock(door, "GET", "/v1/console/support/log", me); log.Code != http.StatusOK || !strings.Contains(log.Body.String(), `"log":[]`) {
		t.Fatalf("log = %d %s", log.Code, log.Body)
	}
	if home := knock(door, "GET", "/", me); home.Code != http.StatusFound || home.Header().Get("Location") != "/admin/console" {
		t.Fatalf("/ = %d to %q", home.Code, home.Header().Get("Location"))
	}
	if js := knock(door, "GET", "/admin/_app/version.json", me); js.Code != http.StatusOK {
		t.Fatalf("a built file = %d", js.Code)
	}
	// A path under the built files that is not a file is not the customer app's page.
	if missing := knock(door, "GET", "/admin/_app/nothing.js", me); missing.Code != http.StatusNotFound {
		t.Fatalf("a file that is not there = %d", missing.Code)
	}
}

// (b) Everyone else gets 404 for every address on the console's listener, static files
// included, whatever else they hold.
func TestConsoleDoor_refusesEveryoneElse(t *testing.T) {
	w, door, one, two := doorWorld(t)

	// A "Sign in as" session, made the old way by the operator in the customer app.
	started := w.do("POST", "/v1/console/support", map[string]any{"organisation": 2, "user_id": two.userID}, asSession(one.session))
	support := cookieOf(started, handler.SessionCookieName)
	if started.Code != http.StatusOK || support == "" {
		t.Fatalf("sign in as = %d %s", started.Code, started.Body)
	}

	callers := []struct {
		who     string
		headers map[string]string
	}{
		{"nobody", nil},
		{"an empty login", asLogin("")},
		{"a login of spaces", asLogin("   ")},
		{"another person on the tailnet", asLogin("someone-else@example.com")},
		{"a login that only starts like the operator's", asLogin("alpha@example.com.evil.example")},
		{"a login that only contains the operator's", asLogin("x-alpha@example.com")},
		{"the other organisation's owner, by login", asLogin(two.email)},
		{"the operator's own customer session", asSession(one.session)},
		{"the operator's own customer session and the kept cookie", cookies(handler.SessionCookieName, one.session, operatorCookie, one.session)},
		{"a customer's session", asSession(two.session)},
		{"the operator's API key", map[string]string{"X-API-Key": one.apiKey}},
		{"the operator's API key as a bearer", asKey(one.apiKey)},
		{"a customer's API key", map[string]string{"X-API-Key": two.apiKey}},
		{"the operator's AI-app token", asKey(one.tag + "-access")},
		{"a customer's AI-app token", asKey(two.tag + "-access")},
		{"a Sign in as session", asSession(support)},
		{"the login in another header", map[string]string{"X-Tailscale-User-Login": "alpha@example.com", "Tailscale-User-Name": "alpha@example.com", "X-Forwarded-User": "alpha@example.com"}},
		{"a wrong login with every customer credential", asLogin("someone-else@example.com", asSession(one.session), map[string]string{"X-API-Key": one.apiKey})},
	}
	for _, c := range callers {
		for _, p := range doorProbes() {
			for _, own := range []bool{false, true} {
				headers := map[string]string{}
				maps.Copy(headers, c.headers)
				if own {
					maps.Copy(headers, ownPage)
				}
				rec := knock(door, p.method, p.path, headers)
				if rec.Code != http.StatusNotFound {
					t.Errorf("%s: %s %s = %d, want 404", c.who, p.method, p.path, rec.Code)
				}
				body := rec.Body.String()
				if body != "404 page not found\n" || strings.Contains(body, one.secret) || strings.Contains(body, two.secret) {
					t.Errorf("%s: %s %s said more than a missing page does: %q", c.who, p.method, p.path, body)
				}
				if rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Content-Security-Policy") != "" {
					t.Errorf("%s: %s %s answered with the console's own headers", c.who, p.method, p.path)
				}
			}
		}
	}

	// Two logins in one request are not an identity, even when one is the operator's.
	r := httptest.NewRequest("GET", "https://"+doorHost+"/v1/console/whoami", nil)
	r.Header.Add(tailnetLoginHeader, "alpha@example.com")
	r.Header.Add(tailnetLoginHeader, "someone-else@example.com")
	rec := httptest.NewRecorder()
	door.ServeHTTP(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Errorf("two login headers = %d, want 404", rec.Code)
	}
}

// With no operator configured nobody is on the list, whatever the header says.
func TestConsoleDoor_nobodyWithoutConfiguration(t *testing.T) {
	t.Setenv("BOOKMEET_OPERATOR_EMAIL", "")
	t.Setenv("BOOKMEET_CONSOLE_LOGINS", " , ,")
	w := newWorld(t)
	if _, _, err := w.m.Console(); err == nil {
		t.Fatal("Console() offered a listener with nobody allowed")
	}
	door := w.m.ConsoleHandler()
	for _, login := range []string{"", "alpha@example.com", ","} {
		for _, p := range doorProbes() {
			if rec := knock(door, p.method, p.path, asLogin(login)); rec.Code != http.StatusNotFound {
				t.Errorf("login %q: %s %s = %d, want 404", login, p.method, p.path, rec.Code)
			}
		}
	}
}

// The console's listener holds no session of its own and reads nobody else's: what a
// handler is given has no cookie, key or token on it, and nothing sets a cookie.
func TestConsoleDoor_readsNoCustomerCredential(t *testing.T) {
	w, _, one, _ := doorWorld(t)
	routes := w.m.tailnetRoutes()
	var seen http.Header
	var operator string
	routes.HandleFunc("GET /probe", tailnetRoute(func(rw http.ResponseWriter, r *http.Request, login string) {
		seen, operator = r.Header.Clone(), login
		rw.WriteHeader(http.StatusNoContent)
	}))
	door := w.m.tailnetDoor(routes)
	rec := knock(door, "GET", "/probe", asLogin("Alpha@Example.com", asSession(one.session),
		map[string]string{"X-API-Key": one.apiKey, "Authorization": "Bearer " + one.apiKey}))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("probe = %d", rec.Code)
	}
	for _, name := range []string{"Cookie", "Authorization", "X-API-Key"} {
		if seen.Get(name) != "" {
			t.Errorf("a console handler was handed the %s header", name)
		}
	}
	// What the operator log records is the Tailscale login, as the door accepted it.
	if operator != "alpha@example.com" {
		t.Errorf("the handler was told the operator is %q", operator)
	}
	for pattern, path := range tailnetInventory {
		if got := knock(w.m.ConsoleHandler(), "GET", path, asLogin("alpha@example.com", asSession(one.session))); got.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s set a cookie", pattern)
		}
	}
}

// (c) The public listener never looks at the header: the operator's login there grants
// nothing, and what only the console's listener serves is not there.
func TestConsoleDoor_publicListenerIgnoresTheHeader(t *testing.T) {
	w, _, one, two := doorWorld(t)
	me := asLogin("alpha@example.com")

	if rec := w.do("GET", "/v1/console/whoami", nil, me); rec.Code != http.StatusNotFound {
		t.Errorf("public whoami with the login = %d, want 404", rec.Code)
	}
	for _, p := range consolePaths {
		var body any
		if p.method != "GET" {
			body = map[string]any{"organisation": 2, "user_id": two.userID}
		}
		rec := w.do(p.method, p.path, body, asLogin("alpha@example.com", ownPage))
		if rec.Code != http.StatusNotFound {
			t.Errorf("public %s %s with the login = %d, want 404: %s", p.method, p.path, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), one.secret) || strings.Contains(rec.Body.String(), two.secret) {
			t.Errorf("public %s %s leaked data", p.method, p.path)
		}
	}
	// It signs nobody in to the customer app either.
	for _, path := range []string{"/v1/users/me", "/v1/event-types", "/v1/bookings", "/v1/api-keys"} {
		if rec := w.do("GET", path, nil, me); rec.Code != http.StatusUnauthorized {
			t.Errorf("public GET %s with only the login = %d, want 401", path, rec.Code)
		}
	}
	// And with a customer's session beside it, the customer is still only themselves.
	rec := w.do("GET", "/v1/users/me", nil, asLogin("alpha@example.com", asSession(two.session)))
	var who struct {
		Email    string `json:"email"`
		Operator bool   `json:"operator"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &who)
	if rec.Code != http.StatusOK || who.Email != two.email || who.Operator {
		t.Errorf("a customer sending the operator's login became %+v (%d)", who, rec.Code)
	}
	if got := w.do("GET", "/v1/console/organisations", nil, asLogin("alpha@example.com", asSession(two.session))); got.Code != http.StatusNotFound {
		t.Errorf("a customer sending the operator's login reached the console: %d", got.Code)
	}
	// The page the public listener serves is the customer app, never marked as the console.
	if page := w.do("GET", "/admin/console", nil, me); strings.Contains(page.Body.String(), "bookmeet-console") {
		t.Error("the public listener served the page marked as the console")
	}
	var n int
	if err := w.central.QueryRow(`SELECT COUNT(*) FROM support_log`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("support log has %d rows (%v)", n, err)
	}
}

// (d) A second person is added, and taken away again, by configuration alone.
func TestConsoleDoor_secondLoginByConfiguration(t *testing.T) {
	w, door, _, _ := doorWorld(t)
	second := asLogin("helper@example.com")
	if rec := knock(door, "GET", "/v1/console/organisations", second); rec.Code != http.StatusNotFound {
		t.Fatalf("before being added = %d, want 404", rec.Code)
	}

	t.Setenv("BOOKMEET_CONSOLE_LOGINS", "third@example.com, Helper@Example.com ,")
	door = w.m.ConsoleHandler() // what a restart with the new configuration serves
	if rec := knock(door, "GET", "/v1/console/organisations", second); rec.Code != http.StatusOK {
		t.Fatalf("after being added = %d, want 200: %s", rec.Code, rec.Body)
	}
	if rec := knock(door, "GET", "/v1/console/whoami", second); !strings.Contains(rec.Body.String(), `"login":"helper@example.com"`) {
		t.Fatalf("whoami for the second person = %s", rec.Body)
	}
	if rec := knock(door, "GET", "/v1/console/organisations", asLogin("alpha@example.com")); rec.Code != http.StatusOK {
		t.Fatalf("the operator, with a second person added = %d", rec.Code)
	}
	if rec := knock(door, "GET", "/v1/console/organisations", asLogin("fourth@example.com")); rec.Code != http.StatusNotFound {
		t.Fatalf("someone not added = %d, want 404", rec.Code)
	}
	// Being on the console's list is nothing in the customer app.
	if rec := w.do("GET", "/v1/console/organisations", nil, second); rec.Code != http.StatusNotFound {
		t.Fatalf("the second person on the public listener = %d, want 404", rec.Code)
	}

	t.Setenv("BOOKMEET_CONSOLE_LOGINS", "third@example.com")
	door = w.m.ConsoleHandler()
	for _, p := range doorProbes() {
		if rec := knock(door, p.method, p.path, asLogin("helper@example.com", ownPage)); rec.Code != http.StatusNotFound {
			t.Errorf("after being removed: %s %s = %d, want 404", p.method, p.path, rec.Code)
		}
	}
}

// (e) A request that could change something must come from the console's own page: its
// origin is the host it was sent to, and it carries the console's header. Reading changes
// nothing.
func TestConsoleDoor_changesOnlyFromItsOwnPage(t *testing.T) {
	w, _, _, _ := doorWorld(t)
	routes := w.m.tailnetRoutes()
	reached := 0
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		routes.HandleFunc(method+" /v1/console/probe", tailnetRoute(func(rw http.ResponseWriter, _ *http.Request, _ string) {
			reached++
			rw.WriteHeader(http.StatusNoContent)
		}))
	}
	door := w.m.tailnetDoor(routes)
	me := "alpha@example.com"

	refused := []struct {
		why     string
		headers map[string]string
	}{
		{"nothing but the login", nil},
		{"the header and no origin", map[string]string{consoleWriteHeader: "1"}},
		{"the origin and no header", map[string]string{"Origin": "https://" + doorHost}},
		{"another site's origin", map[string]string{"Origin": "https://evil.example", consoleWriteHeader: "1"}},
		{"an origin that only starts like the host", map[string]string{"Origin": "https://" + doorHost + ".evil.example", consoleWriteHeader: "1"}},
		{"the host on another port", map[string]string{"Origin": "https://" + doorHost + ":8443", consoleWriteHeader: "1"}},
		{"a null origin", map[string]string{"Origin": "null", consoleWriteHeader: "1"}},
		{"the customer app's origin", map[string]string{"Origin": "http://example.test", consoleWriteHeader: "1"}},
		{"only a referrer", map[string]string{"Referer": "https://" + doorHost + "/admin/console", consoleWriteHeader: "1"}},
		{"the header with another value", map[string]string{"Origin": "https://" + doorHost, consoleWriteHeader: "true"}},
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		for _, c := range refused {
			rec := knock(door, method, "/v1/console/probe", asLogin(me, c.headers))
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s with %s = %d, want 403", method, c.why, rec.Code)
			}
		}
		if reached != 0 {
			t.Fatalf("%s reached its handler %d times while refused", method, reached)
		}
		if rec := knock(door, method, "/v1/console/probe", asLogin(me, ownPage)); rec.Code != http.StatusNoContent {
			t.Errorf("%s from the console's own page = %d, want 204", method, rec.Code)
		}
		if reached != 1 {
			t.Fatalf("%s from the console's own page reached its handler %d times", method, reached)
		}
		reached = 0
		// Someone not on the list is not told that the address exists.
		if rec := knock(door, method, "/v1/console/probe", asLogin("someone-else@example.com", ownPage)); rec.Code != http.StatusNotFound {
			t.Errorf("%s by someone else = %d, want 404", method, rec.Code)
		}
	}

	// Reading changes nothing: no route on the listener today is anything but GET, and a
	// walk of them leaves both organisations and the central log as they were.
	for pattern := range tailnetInventory {
		if !strings.HasPrefix(pattern, "GET ") {
			t.Errorf("%q is not a GET: give it a test of what it changes and who may", pattern)
		}
	}
	w.settle()
	before := map[int64]map[string]string{1: w.snapshot(1), 2: w.snapshot(2)}
	real := w.m.ConsoleHandler()
	for _, path := range tailnetInventory {
		knock(real, "GET", path, asLogin(me))
		knock(real, "HEAD", path, asLogin(me))
	}
	w.settle()
	for id, was := range before {
		if diff := changed(was, w.snapshot(id)); len(diff) > 0 {
			t.Errorf("reading the console changed organisation %d: %v", id, diff)
		}
	}
	var n int
	if err := w.central.QueryRow(`SELECT COUNT(*) FROM support_log`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("support log has %d rows (%v)", n, err)
	}
}

// (f) Every route on the console's listener is in the inventory, is behind the door, and
// is refused when reached any other way; nothing of the customer app is served there.
func TestConsoleDoor_everyRouteIsBehindTheDoor(t *testing.T) {
	w, door, one, _ := doorWorld(t)
	routes := w.m.tailnetRoutes()
	patterns := routes.Patterns()
	if len(patterns) == 0 {
		t.Fatal("no routes: is the table being recorded?")
	}
	for _, p := range patterns {
		if _, ok := tailnetInventory[p]; !ok {
			t.Errorf("route %q is on the console's listener and not in tailnetInventory: add it, and say who may use it", p)
		}
	}
	for p := range tailnetInventory {
		if !slices.Contains(patterns, p) {
			t.Errorf("tailnetInventory lists %q, which is not a route", p)
		}
	}
	me := asLogin("alpha@example.com")
	for _, pattern := range patterns {
		method, _, _ := strings.Cut(pattern, " ")
		path := tailnetInventory[pattern]
		if path == "" {
			continue
		}
		if rec := knock(door, method, path, me); rec.Code == http.StatusNotFound || rec.Code >= 500 {
			t.Errorf("%s for the operator = %d: the inventory's address does not reach it", pattern, rec.Code)
		}
		if rec := knock(door, method, path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s with no identity = %d, want 404", pattern, rec.Code)
		}
		if rec := knock(door, method, path, asLogin("someone-else@example.com")); rec.Code != http.StatusNotFound {
			t.Errorf("%s for someone else = %d, want 404", pattern, rec.Code)
		}
		// The route itself, reached without the door (as a route wired to another
		// listener would be), answers nobody: not even with the header.
		if rec := knock(routes, method, path, me); rec.Code != http.StatusNotFound {
			t.Errorf("%s reached without the door = %d, want 404", pattern, rec.Code)
		}
	}

	// Nothing of the customer app: every route of the public table that is not in the
	// console's inventory is not found there, for the operator too.
	cfg, first := startFirst(t, t.TempDir())
	public := server.Routes(handler.New(first, quiet), &cfg).Patterns()
	if len(public) < 150 {
		t.Fatalf("only %d public routes", len(public))
	}
	for _, pattern := range public {
		if _, ok := tailnetInventory[pattern]; ok {
			continue // the same words, a different handler: "GET /{$}" sends to the console
		}
		method, rest, found := strings.Cut(pattern, " ")
		if !found {
			method, rest = "GET", pattern
		}
		path := fill(t, rest, one)
		if path == "/admin/" {
			path = "/admin/settings"
		}
		rec := knock(door, method, path, asLogin("alpha@example.com", ownPage, asSession(one.session)))
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("the console's listener answered the customer app's %s (%s): %d", pattern, path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), one.secret) {
			t.Errorf("the console's listener leaked data at %s", pattern)
		}
	}
}

// What the console sends back: nothing cached, nothing framed, nothing from another site.
func TestConsoleDoor_headersAndPage(t *testing.T) {
	_, door, _, _ := doorWorld(t)
	me := asLogin("alpha@example.com")
	for pattern, path := range tailnetInventory {
		h := knock(door, "GET", path, me).Header()
		if h.Get("Cache-Control") != "no-store" || h.Get("X-Frame-Options") != "DENY" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" ||
			h.Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Errorf("%s headers = %v", pattern, h)
		}
		if h.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s allows another origin to read it", pattern)
		}
	}

	page := knock(door, "GET", "/admin/console", me)
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, consoleMarker) || !strings.HasPrefix(page.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("console page = %d, marked: %v", page.Code, strings.Contains(body, consoleMarker))
	}
	if strings.Contains(body, "fonts.googleapis.com") || strings.Contains(body, "fonts.gstatic.com") || shellOutsideLink.MatchString(body) {
		t.Error("the console page loads something from another site")
	}
	policy := page.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'self' 'sha256-", "connect-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'self'"} {
		if !strings.Contains(policy, want) {
			t.Errorf("page policy lacks %q: %s", want, policy)
		}
	}
	if strings.Contains(policy, "script-src 'self' 'unsafe-inline'") || strings.Contains(policy, "unsafe-eval") || strings.Contains(policy, "https:") {
		t.Errorf("page policy is loose: %s", policy)
	}
	// Every inline script on the page is one the policy names, so the page can start.
	scripts := shellInlineScript.FindAllStringSubmatch(body, -1)
	if len(scripts) == 0 {
		t.Fatal("the page has no start-up script: has the build changed shape?")
	}
	for _, s := range scripts {
		sum := sha256.Sum256([]byte(s[1]))
		if !strings.Contains(policy, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
			t.Error("an inline script on the page is not in its policy")
		}
	}
}

// The listener's address is the loopback one whatever the port says.
func TestConsoleDoor_listensOnLoopbackOnly(t *testing.T) {
	for port, want := range map[string]string{"": "127.0.0.1:3001", "3462": "127.0.0.1:3462", " 8443 ": "127.0.0.1:8443"} {
		t.Setenv("BOOKMEET_CONSOLE_PORT", port)
		if got, err := ConsoleAddr(); err != nil || got != want {
			t.Errorf("port %q: %q, %v; want %q", port, got, err, want)
		}
	}
	for _, port := range []string{"0", "70000", "0.0.0.0:3001", ":3001", "http", "-1", "3001;"} {
		t.Setenv("BOOKMEET_CONSOLE_PORT", port)
		if got, err := ConsoleAddr(); err == nil {
			t.Errorf("port %q was accepted as %q", port, got)
		}
	}
	for value, want := range map[string]bool{"": false, "tailnet": true, " Tailnet ": true, "on": false, "1": false, "public": false} {
		t.Setenv("BOOKMEET_CONSOLE", value)
		if ConsoleWanted() != want {
			t.Errorf("BOOKMEET_CONSOLE=%q: wanted = %v", value, !want)
		}
	}
}
