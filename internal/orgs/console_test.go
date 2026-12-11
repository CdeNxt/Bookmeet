package orgs

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/uid"
)

// The console (internal/orgs/console.go, console_handoff.go). Every test goes through the
// real handlers: the console's own listener for what the operator does, the public one for
// everything a customer, or anyone else, can send.

const operatorLogin = "alpha@example.com"

// why is the reason every "Sign in as" must give.
var why = map[string]any{"reason": "They asked for help with their booking page"}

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

// openConsole opens the console's own listener for this world, with organisation 1's
// owner as the operator: their Tailscale login is the address in BOOKMEET_OPERATOR_EMAIL.
func (w *world) openConsole() {
	w.t.Helper()
	w.t.Setenv("BOOKMEET_OPERATOR_EMAIL", operatorLogin)
	w.t.Setenv("BOOKMEET_CONSOLE_LOGINS", "")
	w.org(1).handler.SetOperator(operatorLogin)
	w.door = w.m.ConsoleHandler()
}

// consoleWorld is the two-organisation world with the console open.
func consoleWorld(t *testing.T) (*world, *tenant, *tenant) {
	w := newWorld(t)
	w.openConsole()
	return w, w.tenants[1], w.tenants[2]
}

// knockWith is knock with a JSON body.
func knockWith(h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, "https://"+doorHost+path, rd)
	r.RemoteAddr = "127.0.0.1:51000"
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// console is one request by the operator, from the console's own page.
func (w *world) console(method, path string, body any) *httptest.ResponseRecorder {
	w.t.Helper()
	if w.door == nil {
		w.t.Fatal("the console is not open in this world: use consoleWorld or openConsole")
	}
	return knockWith(w.door, method, path, body, asLogin(operatorLogin, ownPage))
}

func personPath(org int64, userID, what string) string {
	return fmt.Sprintf("/v1/console/customers/%d/people/%s/%s", org, userID, what)
}

// signInAs starts a "Sign in as" from the console and returns the one-time address, as a
// path on the customer app.
func (w *world) signInAs(org int64, userID string) string {
	w.t.Helper()
	rec := w.console("POST", personPath(org, userID, "support"), why)
	if rec.Code != http.StatusOK {
		w.t.Fatalf("sign in as = %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		w.t.Fatal("the console set a cookie")
	}
	var out struct {
		Open string `json:"open"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	u, err := url.Parse(out.Open)
	if err != nil || u.Scheme+"://"+u.Host != w.cfg.BaseURL || u.Path != handoffPath || len(u.Query().Get("code")) != handoffCodeLen {
		w.t.Fatalf("hand-off address %q (%v)", out.Open, err)
	}
	return u.RequestURI()
}

// supportSession is signInAs followed by the tab the console opens: the session's cookie.
func (w *world) supportSession(org int64, userID string) string {
	w.t.Helper()
	in := w.do("GET", w.signInAs(org, userID), nil, nil)
	s := cookieOf(in, handler.SessionCookieName)
	if in.Code != http.StatusSeeOther || in.Header().Get("Location") != "/admin/" || s == "" {
		w.t.Fatalf("entering = %d to %q, session %q: %s", in.Code, in.Header().Get("Location"), s, in.Body)
	}
	return s
}

func (w *world) count(query string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.central.QueryRow(query, args...).Scan(&n); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// addMember puts a second person in an organisation, signed in.
func (w *world) addMember(org int64, email, name string) *tenant {
	w.t.Helper()
	m := &tenant{id: org, userID: uid.New(), email: email}
	w.exec(org, `INSERT INTO users (id, email, name, iana_timezone, password_hash, email_login) VALUES (?, ?, ?, 'UTC', 'x', 1)`,
		m.userID, email, name)
	m.session, m.apiKey = w.signIn(m)
	return m
}

// oldConsolePaths is the console that used to be inside the customer app.
var oldConsolePaths = []struct{ method, path string }{
	{"GET", "/v1/console/organisations"},
	{"GET", "/v1/console/support/log"},
	{"POST", "/v1/console/support"},
	{"POST", "/v1/console/support/end"},
	{"GET", "/v1/console/flags"},
	{"PUT", "/v1/console/flags"},
	{"GET", "/v1/console/invitations"},
	{"POST", "/v1/console/invitations"},
	{"POST", "/v1/console/invitations/withdraw"},
}

// publicConsoleProbes is every console address, old and new, as sent to the public
// listener.
func publicConsoleProbes(two *tenant) []struct{ method, path string } {
	out := slices.Clone(oldConsolePaths)
	for pattern, path := range tailnetInventory {
		method, _, _ := strings.Cut(pattern, " ")
		if strings.HasPrefix(path, "/v1/console/") {
			out = append(out, struct{ method, path string }{method, strings.ReplaceAll(path, "/people/x/", "/people/"+two.userID+"/")})
		}
	}
	return out
}

// The console inside the customer app is gone: its routes are a page that is not there,
// for everyone, the operator's own customer session included; and no console route of the
// new listener is served on the public one.
func TestConsole_isNotInTheCustomerApp(t *testing.T) {
	w, one, two := consoleWorld(t)
	support := w.supportSession(2, two.userID)
	logged := w.count(`SELECT COUNT(*) FROM support_log`)
	w.settle()
	before := map[int64]map[string]string{1: w.snapshot(1), 2: w.snapshot(2)}

	callers := map[string]map[string]string{
		"nobody":                                nil,
		"the operator's own customer session":   asSession(one.session),
		"the operator's session and old cookie": cookies(handler.SessionCookieName, one.session, "bookmeet_operator", one.session),
		"the operator's API key":                asKey(one.apiKey),
		"the operator's AI-app token":           asKey(one.tag + "-access"),
		"a customer's session":                  asSession(two.session),
		"a customer's API key":                  asKey(two.apiKey),
		"a customer's AI-app token":             asKey(two.tag + "-access"),
		"a Sign in as session":                  asSession(support),
		"the operator's Tailscale login":        asLogin(operatorLogin, ownPage),
		"the login and the operator's session":  asLogin(operatorLogin, map[string]string{consoleWriteHeader: "1"}, asSession(one.session)),
	}
	for who, headers := range callers {
		for _, p := range publicConsoleProbes(two) {
			var body any
			if p.method != "GET" {
				body = map[string]any{"organisation": 2, "user_id": two.userID, "flag": "telegram", "on": true, "state": "on",
					"name": "X", "email": "x@example.com"}
			}
			rec := w.do(p.method, p.path, body, headers)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: public %s %s = %d, want 404: %s", who, p.method, p.path, rec.Code, rec.Body)
			}
			if strings.Contains(rec.Body.String(), one.secret) || strings.Contains(rec.Body.String(), two.secret) {
				t.Errorf("%s: public %s %s leaked data", who, p.method, p.path)
			}
			if rec.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s: public %s %s set a cookie", who, p.method, p.path)
			}
		}
	}
	// Nobody is told they are an operator, and the page the public listener serves at the
	// console's address is the customer app's, unmarked.
	me := w.do("GET", "/v1/users/me", nil, asSession(one.session))
	if me.Code != http.StatusOK || strings.Contains(me.Body.String(), `"operator"`) {
		t.Errorf("/v1/users/me for the operator's customer session = %d %s", me.Code, me.Body)
	}
	for _, path := range []string{"/admin/console", "/admin/console/customers/2"} {
		if page := w.do("GET", path, nil, asSession(one.session)); strings.Contains(page.Body.String(), "bookmeet-console") {
			t.Errorf("the public listener served %s marked as the console", path)
		}
	}
	// Nothing was started, switched, sent or invited.
	w.settle()
	for id, was := range before {
		if diff := changed(was, w.snapshot(id)); len(diff) > 0 {
			t.Errorf("the public console addresses changed organisation %d: %v", id, diff)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM support_log`); n != logged {
		t.Errorf("support log went from %d to %d rows", logged, n)
	}
	for _, table := range []string{"support_handoffs", "console_actions", "account_flags", "account_invitations"} {
		if n := w.count(`SELECT COUNT(*) FROM ` + table); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
}

// ownInventory is every route the manager itself serves on the public listener, and what
// its credential is. A route added to ownRoutes without a line here fails.
var ownInventory = map[string]string{
	"GET /join/{token}":  "an unused invitation's link",
	"POST /join/{token}": "an unused invitation's link",
	"GET /support/enter": "a one-time code the console made for a Sign in as session",
	"POST /beta":         "none: anyone may ask to join the beta (honeypot, fill time, limit per address)",
}

func TestOwnRoutes_inventory(t *testing.T) {
	w, _, _ := consoleWorld(t)
	patterns := w.m.ownRoutes().Patterns()
	for _, p := range patterns {
		if _, ok := ownInventory[p]; !ok {
			t.Errorf("route %q is the manager's own on the public listener and not in ownInventory: say what its credential is", p)
		}
		if _, ok := routeRules[p]; ok {
			t.Errorf("route %q is both the manager's own and an organisation's", p)
		}
		if strings.Contains(p, "/console") {
			t.Errorf("route %q puts the console on the public listener", p)
		}
	}
	for p := range ownInventory {
		if !slices.Contains(patterns, p) {
			t.Errorf("ownInventory lists %q, which is not a route", p)
		}
	}
}

type customersReply struct {
	Total     int `json:"total"`
	Customers []struct {
		ID      int64                 `json:"id"`
		Name    string                `json:"name"`
		Members int                   `json:"members"`
		Owner   *handler.SupportUser  `json:"owner"`
		Matched []handler.SupportUser `json:"matched"`
	} `json:"customers"`
}

func (w *world) customers(q string) customersReply {
	w.t.Helper()
	rec := w.console("GET", "/v1/console/customers?q="+url.QueryEscape(q), nil)
	var out customersReply
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		w.t.Fatalf("customers %q = %d %s (%v)", q, rec.Code, rec.Body, err)
	}
	return out
}

func TestConsole_listsAndSearchesCustomers(t *testing.T) {
	w, one, two := consoleWorld(t)
	member := w.addMember(2, "dana@bravo.example", "Dana Quill")

	all := w.customers("")
	if all.Total != 2 || len(all.Customers) != 2 || all.Customers[1].Name != "Bravo" || all.Customers[1].Members != 2 ||
		all.Customers[1].Owner == nil || all.Customers[1].Owner.Email != two.email || all.Customers[0].Owner.Email != one.email {
		t.Fatalf("list = %+v", all)
	}
	for _, c := range []struct {
		q    string
		want []int64
	}{
		{"bravo", []int64{2}},      // the account's name, and its people's addresses
		{"BRAV", []int64{2}},       // any case
		{"quill", []int64{2}},      // a member's name
		{"dana@bravo", []int64{2}}, // a member's email address
		{one.email, []int64{1}},    // an owner's email address
		{"example.com", []int64{1, 2}},
		{"nobody-at-all", nil},
	} {
		got := w.customers(c.q)
		var ids []int64
		for _, a := range got.Customers {
			ids = append(ids, a.ID)
		}
		if !slices.Equal(ids, c.want) || got.Total != 2 {
			t.Errorf("search %q = accounts %v of %d, want %v", c.q, ids, got.Total, c.want)
		}
	}
	// A match by person says who, and names nobody from another account.
	found := w.customers("quill")
	if len(found.Customers) != 1 || len(found.Customers[0].Matched) != 1 || found.Customers[0].Matched[0].ID != member.userID {
		t.Fatalf("search by member = %+v", found)
	}
	// Searching reads names and addresses only: a guest, a meeting type or a calendar's
	// account is not something an account can be found by.
	for _, q := range []string{"guest-bravo", two.slug, "calendar.example.com", "friend"} {
		if got := w.customers(q); len(got.Customers) != 0 {
			t.Errorf("search %q found %+v", q, got.Customers)
		}
	}
}

type customerReply struct {
	ID      int64                `json:"id"`
	Name    string               `json:"name"`
	Created string               `json:"created_at"`
	Active  string               `json:"last_active"`
	Owner   *handler.SupportUser `json:"owner"`
	People  []struct {
		handler.SupportUser
		Connected []string `json:"connected"`
		Features  []struct {
			Key string `json:"key"`
			On  bool   `json:"on"`
			Own string `json:"own"`
		} `json:"features"`
	} `json:"people"`
	Account *struct {
		On  map[string]bool `json:"on"`
		Own map[string]bool `json:"own"`
	} `json:"account"`
	Log     []supportLogEntry `json:"log"`
	Actions []consoleAction   `json:"actions"`
}

func (w *world) customer(id int64) (customerReply, string) {
	w.t.Helper()
	rec := w.console("GET", fmt.Sprintf("/v1/console/customers/%d", id), nil)
	var out customerReply
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		w.t.Fatalf("customer %d = %d %s (%v)", id, rec.Code, rec.Body, err)
	}
	return out, rec.Body.String()
}

func (c customerReply) feature(userID, key string) (on bool, own string) {
	for _, p := range c.People {
		if p.ID == userID {
			for _, f := range p.Features {
				if f.Key == key {
					return f.On, f.Own
				}
			}
		}
	}
	return false, "missing"
}

// One customer's page: who is in it and what kinds of thing they connected, and nothing
// of another customer's, and nothing a name does not need.
func TestConsole_customerPage(t *testing.T) {
	w, one, two := consoleWorld(t)
	member := w.addMember(2, "dana@bravo.example", "Dana Quill")
	w.exec(2, `INSERT INTO zoom_connections (user_id, access_token_enc, zoom_user_id) VALUES (?, 'ZOOMTOKEN-bravo', 'ZOOMUSER-bravo')`, member.userID)
	w.exec(2, `INSERT INTO telegram_links (user_id, chat_id, telegram_name, linked_at) VALUES (?, 424242, 'TELEGRAMNAME-bravo', ?)`, member.userID, now())
	w.exec(2, `INSERT INTO gmail_senders (user_id, email, refresh_token_enc, connected_at) VALUES (?, 'GMAILADDRESS-bravo@example.com', 'GMAILTOKEN-bravo', ?)`, member.userID, now())
	w.supportSession(1, one.userID) // a log entry that belongs to the other account

	c, raw := w.customer(2)
	if c.ID != 2 || c.Name != "Bravo" || c.Owner == nil || c.Owner.Email != two.email || c.Created == "" || c.Active == "" || len(c.People) != 2 {
		t.Fatalf("customer page = %s", raw)
	}
	byID := map[string][]string{}
	for _, p := range c.People {
		byID[p.ID] = p.Connected
		if len(p.Features) == 0 {
			t.Errorf("%s has no feature switches listed", p.Email)
		}
	}
	// The owner's seeded Google calendar and AI app; the member's Zoom, Gmail and Telegram.
	if got := byID[two.userID]; !slices.Equal(got, []string{"Google Calendar", "An AI app"}) {
		t.Errorf("owner's connections = %v", got)
	}
	if got := byID[member.userID]; !slices.Equal(got, []string{"Zoom", "Gmail, to send from", "Telegram"}) {
		t.Errorf("member's connections = %v", got)
	}
	// Names of kinds only: no account address, token, chat, client, booking or guest.
	for _, never := range []string{
		"calendar.example.com", "ZOOMTOKEN", "ZOOMUSER", "TELEGRAMNAME", "424242", "GMAILADDRESS", "GMAILTOKEN",
		two.tag + "-client", two.secret + " app", two.tag + "-access", two.apiKey, two.session, two.slug,
		"guest-" + two.tag, two.secret + " guest", two.secret + " meeting", two.bookingID, two.linkToken, "password\":", "password_hash", "token",
	} {
		if strings.Contains(raw, never) {
			t.Errorf("customer page carries %q", never)
		}
	}
	// And nothing of the other customer: not its people, its data, or its log.
	for _, never := range []string{one.secret, one.email, one.userID, one.slug} {
		if strings.Contains(raw, never) {
			t.Errorf("organisation 2's page carries organisation 1's %q", never)
		}
	}
	if len(c.Log) != 0 {
		t.Errorf("organisation 2's page shows another account's Sign in as log: %+v", c.Log)
	}
	first, rawFirst := w.customer(1)
	if len(first.Log) != 1 || first.Log[0].User != one.email || first.Log[0].Operator != operatorLogin {
		t.Errorf("organisation 1's log = %+v", first.Log)
	}
	for _, never := range []string{two.secret, two.email, two.userID, member.email, "Dana"} {
		if strings.Contains(rawFirst, never) {
			t.Errorf("organisation 1's page carries organisation 2's %q", never)
		}
	}
	if first.Account != nil || c.Account == nil {
		t.Errorf("account-wide features: first %v, second %v; want only the hosted account to have them", first.Account, c.Account)
	}
	for _, id := range []string{"99", "0", "-1", "abc", "2x"} {
		if rec := w.console("GET", "/v1/console/customers/"+id, nil); rec.Code != http.StatusNotFound {
			t.Errorf("customer %q = %d, want 404", id, rec.Code)
		}
	}
}

// telegramFor is what one signed-in person is told about Telegram, a feature the flag
// withholds, through their organisation's own API.
func (w *world) telegramFor(session string) bool {
	w.t.Helper()
	rec := w.do("GET", "/v1/settings/assistant", nil, asSession(session))
	var out struct {
		Telegram struct {
			Available bool `json:"available"`
		} `json:"telegram"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		w.t.Fatalf("assistant settings = %d %s", rec.Code, rec.Body)
	}
	return out.Telegram.Available
}

// A feature switched for a person changes that person, in that organisation, and nobody
// else anywhere; and the record says who did it.
func TestConsole_featureForOnePerson(t *testing.T) {
	w, one, two := consoleWorld(t)
	member := w.addMember(2, "dana@bravo.example", "Dana Quill")
	other := w.addMember(1, "omar@alpha.example", "Omar Reed")
	w.settle()
	before := map[int64]map[string]string{1: w.snapshot(1), 2: w.snapshot(2)}
	if w.telegramFor(member.session) || w.telegramFor(two.session) {
		t.Fatal("Telegram is on before anything was switched")
	}

	rec := w.console("PUT", personPath(2, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch = %d %s", rec.Code, rec.Body)
	}
	if !w.telegramFor(member.session) {
		t.Fatal("switched on for the member, Telegram is still off for them")
	}
	if w.telegramFor(two.session) {
		t.Fatal("switched on for one member, Telegram is on for the account's owner too")
	}
	if w.telegramFor(other.session) {
		t.Fatal("switched on for a member of organisation 2, Telegram is on in organisation 1")
	}
	c, _ := w.customer(2)
	if on, own := c.feature(member.userID, "telegram"); !on || own != "on" {
		t.Errorf("the page shows the member's Telegram as on=%v own=%q", on, own)
	}
	if on, own := c.feature(two.userID, "telegram"); on || own != "" {
		t.Errorf("the page shows the owner's Telegram as on=%v own=%q", on, own)
	}
	if c.Account.On["telegram"] || c.Account.Own["telegram"] {
		t.Errorf("the account's own Telegram setting changed: %+v", c.Account)
	}

	// Only that organisation changed, and in it only the switches.
	if diff := changed(before[1], w.snapshot(1)); len(diff) > 0 {
		t.Errorf("organisation 1 changed: %v", diff)
	}
	after := w.snapshot(2)
	for table, was := range before[2] {
		if table != "feature_flag_overrides" && after[table] != was {
			t.Errorf("organisation 2's %s changed", table)
		}
	}
	var rows int
	var who, by string
	if err := w.org(2).db.QueryRow(`SELECT COUNT(*), MAX(user_id), MAX(set_by) FROM feature_flag_overrides`).Scan(&rows, &who, &by); err != nil ||
		rows != 1 || who != member.userID || by != operatorLogin {
		t.Fatalf("switches stored: %d rows, for %q, by %q (%v)", rows, who, by, err)
	}
	if n := w.count(`SELECT COUNT(*) FROM account_flags`); n != 0 {
		t.Errorf("a person's switch wrote %d account flags", n)
	}
	// The record: who, what, for whom.
	if n := w.count(`SELECT COUNT(*) FROM console_actions WHERE operator = ? AND action = 'feature' AND org_id = 2
		AND user_id = ? AND user_email = ? AND detail = 'telegram: on'`, operatorLogin, member.userID, member.email); n != 1 {
		t.Errorf("the record has %d matching rows", n)
	}
	if len(c.Actions) != 1 || c.Actions[0].Operator != operatorLogin || c.Actions[0].User != member.email {
		t.Errorf("the page's record = %+v", c.Actions)
	}

	// The person's switch comes before the account's, both ways; clearing it follows the
	// account again.
	w.setConsoleFlag(one, 2, "telegram", true)
	if rec := w.console("PUT", personPath(2, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "off"}); rec.Code != http.StatusOK {
		t.Fatalf("switch off = %d %s", rec.Code, rec.Body)
	}
	if w.telegramFor(member.session) || !w.telegramFor(two.session) {
		t.Fatal("off for the member and on for the account: the member should be off, the owner on")
	}
	if rec := w.console("PUT", personPath(2, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "default"}); rec.Code != http.StatusOK {
		t.Fatalf("clear = %d %s", rec.Code, rec.Body)
	}
	if !w.telegramFor(member.session) {
		t.Fatal("with their own switch cleared, the member does not follow the account")
	}

	// A person is switched in their own account only, and only a real person and flag.
	for what, c := range map[string]struct {
		path string
		body map[string]any
		want int
	}{
		"organisation 1's person through organisation 2": {personPath(2, other.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"}, 404},
		"organisation 2's person through organisation 1": {personPath(1, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"}, 404},
		"nobody":                         {personPath(2, "no-such-person", "flags"), map[string]any{"flag": "telegram", "state": "on"}, 404},
		"an account that is not there":   {personPath(99, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"}, 404},
		"a flag that is not there":       {personPath(2, member.userID, "flags"), map[string]any{"flag": "nonsense", "state": "on"}, 404},
		"the kill switch for one person": {personPath(2, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "forced_off"}, 400},
	} {
		recorded := w.count(`SELECT COUNT(*) FROM console_actions`)
		if rec := w.console("PUT", c.path, c.body); rec.Code != c.want {
			t.Errorf("%s = %d, want %d: %s", what, rec.Code, c.want, rec.Body)
		}
		if n := w.count(`SELECT COUNT(*) FROM console_actions`); n != recorded {
			t.Errorf("%s was written to the record", what)
		}
	}
	if w.telegramFor(other.session) {
		t.Fatal("a refused switch switched Telegram on in organisation 1")
	}
	// The account's own owner still cannot switch it, for themself or anyone.
	w.org(2).handler.SetHosted(true)
	if rec := w.do("PUT", "/v1/feature-flags/telegram", map[string]any{"user_id": member.userID, "state": "off"}, asSession(two.session)); rec.Code != http.StatusForbidden {
		t.Errorf("the account's owner switching a person's flag = %d, want 403", rec.Code)
	}
}

// tokenIn finds the reset token in an email as the test mail server received it.
func tokenIn(msg string) string {
	plain := strings.NewReplacer("=\r\n", "", "=\n", "", "=3D", "=").Replace(msg)
	if m := regexp.MustCompile(`reset-password\?token=([0-9a-f]{64})`).FindStringSubmatch(plain); m != nil {
		return m[1]
	}
	return ""
}

// A password-reset email goes to that person, through their organisation's ordinary mailer
// and the ordinary reset flow; the console's answer and record carry no token and no link.
func TestConsole_sendsAPasswordResetEmail(t *testing.T) {
	w, one, two := consoleWorld(t)
	member := w.addMember(2, "dana@bravo.example", "Dana Quill")
	oneBefore, twoBefore := len(one.mail.messages()), len(two.mail.messages())

	rec := w.console("POST", personPath(2, member.userID, "reset"), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"to":"dana@bravo.example"`) {
		t.Fatalf("send reset = %d %s", rec.Code, rec.Body)
	}
	msg := waitFor(two.mail, "Reset your Bookmeet password", 5*time.Second)
	if msg == "" {
		t.Fatal("no reset email reached the organisation's mail server")
	}
	token := tokenIn(msg)
	if token == "" || !strings.Contains(msg, "dana@bravo.example") {
		t.Fatalf("the email is not the reset email for the member: %s", msg)
	}
	if n := len(two.mail.messages()) - twoBefore; n != 1 {
		t.Errorf("organisation 2's mail server took %d messages, want 1", n)
	}
	// One recipient, the member: not the account's owner, and not the operator.
	if strings.Count(msg, "RCPT TO:") != 1 || !strings.Contains(msg, "RCPT TO:<dana@bravo.example>") ||
		strings.Contains(msg, "<"+two.email+">\r\nSubject") || strings.Contains(msg, operatorLogin) {
		t.Errorf("the reset email went to someone besides the member: %s", msg)
	}
	if n := len(one.mail.messages()) - oneBefore; n != 0 {
		t.Errorf("organisation 1's mail server sent %d messages for organisation 2", n)
	}
	// The console never sees it: not in the answer, the page, or the record.
	page := w.console("GET", "/v1/console/customers/2", nil)
	var details string
	rows, err := w.central.Query(`SELECT operator || '|' || action || '|' || user_email || '|' || detail FROM console_actions`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d string
		_ = rows.Scan(&d)
		details += d + "\n"
	}
	rows.Close()
	for what, text := range map[string]string{"answer": rec.Body.String(), "page": page.Body.String(), "record": details} {
		for _, never := range []string{token, "reset-password", "token", "password\":", "http"} {
			if strings.Contains(text, never) {
				t.Errorf("the console's %s carries %q: %s", what, never, text)
			}
		}
	}
	if details != operatorLogin+"|password_reset|dana@bravo.example|password-reset email\n" {
		t.Errorf("the record = %q", details)
	}
	// It is the ordinary flow: one token, for that person, stored as a hash, good for an hour.
	var n int
	var who, hash, expires string
	if err := w.org(2).db.QueryRow(`SELECT COUNT(*), MAX(user_id), MAX(token_hash), MAX(expires_at) FROM password_reset_tokens`).
		Scan(&n, &who, &hash, &expires); err != nil || n != 1 || who != member.userID || hash != fmt.Sprintf("%x", sha256.Sum256([]byte(token))) {
		t.Fatalf("tokens: %d, for %q (%v)", n, who, err)
	}
	if at, err := time.Parse(time.RFC3339, expires); err != nil || time.Until(at) > time.Hour || time.Until(at) < 59*time.Minute {
		t.Errorf("the token expires %q, want an hour from now", expires)
	}
	if err := w.org(1).db.QueryRow(`SELECT COUNT(*) FROM password_reset_tokens`).Scan(&n); err != nil || n != 0 {
		t.Errorf("organisation 1 has %d reset tokens", n)
	}
	// And the person, not the operator, sets the password with it.
	done := w.do("POST", "/v1/auth/password/reset", map[string]any{"token": token, "new_password": "dana-new-password-1"}, nil)
	if done.Code != http.StatusOK {
		t.Fatalf("using the emailed link = %d %s", done.Code, done.Body)
	}
	if in := w.do("POST", "/v1/auth/login/email", map[string]any{"email": member.email, "password": "dana-new-password-1"}, nil); in.Code != http.StatusOK {
		t.Fatalf("signing in with the new password = %d %s", in.Code, in.Body)
	}

	// Refusals say so plainly, send nothing and leave no token.
	sent := len(two.mail.messages())
	refused := func(what, path string, status int, says string) {
		t.Helper()
		rec := w.console("POST", path, nil)
		if rec.Code != status || !strings.Contains(rec.Body.String(), says) {
			t.Errorf("%s = %d %s, want %d saying %q", what, rec.Code, rec.Body, status, says)
		}
	}
	refused("a person of another account", personPath(1, member.userID, "reset"), 404, "not in the account")
	refused("nobody", personPath(2, "no-such-person", "reset"), 404, "not in the account")
	w.exec(2, `UPDATE users SET email_login = 0 WHERE id = ?`, member.userID)
	refused("someone with no password sign-in", personPath(2, member.userID, "reset"), 409, "No email was sent")
	w.exec(2, `UPDATE users SET email_login = 1 WHERE id = ?`, member.userID)
	w.clearMail(two)
	refused("an account that cannot send email", personPath(2, member.userID, "reset"), 409, "This account cannot send email")
	time.Sleep(300 * time.Millisecond)
	if n := len(two.mail.messages()); n != sent {
		t.Errorf("%d emails went out for refused requests", n-sent)
	}
	if err := w.org(2).db.QueryRow(`SELECT COUNT(*) FROM password_reset_tokens WHERE used_at IS NULL`).Scan(&n); err != nil || n != 0 {
		t.Errorf("refused requests left %d unused tokens (%v)", n, err)
	}
	if n := w.count(`SELECT COUNT(*) FROM console_actions WHERE detail LIKE 'password-reset email (not sent%'`); n != 2 {
		t.Errorf("the record has %d refused sends, want 2", n)
	}
}

// The hand-off: the console's "Sign in as" answers with an address that opens the session
// once, in the customer app.
func TestHandoff_opensTheSessionOnce(t *testing.T) {
	w, one, two := consoleWorld(t)
	address := w.signInAs(2, two.userID)
	code := address[strings.Index(address, "code=")+5:]

	// The start is in the log with the operator's Tailscale login, before anything is opened.
	var operator, user, hash, ended string
	if err := w.central.QueryRow(`SELECT operator, user_email, session_hash, ended_at FROM support_log WHERE org_id = 2`).
		Scan(&operator, &user, &hash, &ended); err != nil || operator != operatorLogin || user != two.email || ended != "" {
		t.Fatalf("log after start: by %q for %q ended %q (%v)", operator, user, ended, err)
	}
	// Only a hash of the code is kept, and the session's id is nowhere readable.
	var stored, sealed, boundTo string
	if err := w.central.QueryRow(`SELECT code_hash, sealed, session_hash FROM support_handoffs`).Scan(&stored, &sealed, &boundTo); err != nil {
		t.Fatal(err)
	}
	var sessionID string
	if err := w.org(2).db.QueryRow(`SELECT id FROM sessions WHERE support_by != ''`).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	if stored != handoffHash(code) || strings.Contains(stored+sealed+boundTo, code) || strings.Contains(stored+sealed+boundTo, sessionID) ||
		boundTo != sessionHash(sessionID) || boundTo != hash {
		t.Fatalf("hand-off stored as hash %q sealed %q for %q", stored, sealed, boundTo)
	}

	in := w.do("GET", address, nil, nil)
	if in.Code != http.StatusSeeOther || in.Header().Get("Location") != "/admin/" || cookieOf(in, handler.SessionCookieName) != sessionID {
		t.Fatalf("entering = %d to %q", in.Code, in.Header().Get("Location"))
	}
	if in.Header().Get("Cache-Control") != "no-store" || in.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("entering: headers %v", in.Header())
	}
	for _, c := range in.Result().Cookies() {
		if c.Name == handler.SessionCookieName && (!c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge > 3600 || c.MaxAge < 3500) {
			t.Errorf("the session cookie: %+v", c)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM support_handoffs`); n != 0 {
		t.Fatalf("the code's row is still there after use (%d)", n)
	}

	// It is that person's web admin, with the banner's details, and nothing more.
	me := w.do("GET", "/v1/users/me", nil, asSession(sessionID))
	var who struct {
		Email   string            `json:"email"`
		Support map[string]string `json:"support"`
	}
	_ = json.Unmarshal(me.Body.Bytes(), &who)
	if me.Code != http.StatusOK || who.Email != two.email || who.Support["by"] != operatorLogin || who.Support["organisation"] != "Bravo" {
		t.Fatalf("me as the user = %d %s", me.Code, me.Body)
	}
	list := w.do("GET", "/v1/event-types", nil, asSession(sessionID))
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), one.secret) || !strings.Contains(list.Body.String(), two.slug) {
		t.Fatalf("event types as the user = %d %s", list.Code, list.Body)
	}

	// Used once: the same address again is a page that is not there, and hands out nothing.
	for range 3 {
		again := w.do("GET", address, nil, nil)
		if again.Code != http.StatusNotFound || again.Body.String() != "404 page not found\n" || again.Header().Get("Set-Cookie") != "" {
			t.Fatalf("second use = %d %q, cookie %q", again.Code, again.Body, again.Header().Get("Set-Cookie"))
		}
		if again.Header().Get("Cache-Control") != "no-store" || again.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("second use: headers %v", again.Header())
		}
	}
	// The session that was opened is not ended by the dead address.
	if got := w.do("GET", "/v1/users/me", nil, asSession(sessionID)); got.Code != http.StatusOK {
		t.Fatalf("trying the used address ended the session: %d", got.Code)
	}

	// "End support session" in the app's banner is signing out: the session is gone and
	// the log has the end.
	w.do("POST", "/v1/auth/logout", nil, asSession(sessionID))
	if got := w.do("GET", "/v1/users/me", nil, asSession(sessionID)); got.Code != http.StatusUnauthorized {
		t.Fatalf("the support session still works after it was ended: %d", got.Code)
	}
	if err := w.central.QueryRow(`SELECT ended_at FROM support_log WHERE org_id = 2`).Scan(&ended); err != nil || ended == "" {
		t.Fatalf("log after the end: ended %q (%v)", ended, err)
	}
	log := w.console("GET", "/v1/console/support/log", nil)
	if log.Code != http.StatusOK || !strings.Contains(log.Body.String(), `"how":"returned"`) || !strings.Contains(log.Body.String(), two.email) ||
		!strings.Contains(log.Body.String(), `"operator":"`+operatorLogin+`"`) {
		t.Fatalf("log = %d %s", log.Code, log.Body)
	}
}

// A code that is wrong, late, or for a session that is gone opens nothing.
func TestHandoff_refusesEverythingElse(t *testing.T) {
	w, one, two := consoleWorld(t)
	dead := func(what, address string, headers map[string]string) {
		t.Helper()
		rec := w.do("GET", address, nil, headers)
		if rec.Code != http.StatusNotFound || rec.Body.String() != "404 page not found\n" {
			t.Errorf("%s = %d %q, want a plain 404", what, rec.Code, rec.Body)
		}
		if rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Location") != "" {
			t.Errorf("%s handed out a cookie or a redirect", what)
		}
	}
	supportSessions := func() int {
		var n int
		if err := w.org(2).db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE support_by != ''`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Wrong codes, with a real one waiting.
	address := w.signInAs(2, two.userID)
	code := address[strings.Index(address, "code=")+5:]
	flipped := "A" + code[1:]
	if code[0] == 'A' {
		flipped = "B" + code[1:]
	}
	for what, c := range map[string]string{
		"no code":                    "",
		"an empty code":              "?code=",
		"a short code":               "?code=abc",
		"a code one character off":   "?code=" + flipped,
		"a code with more after it":  "?code=" + code + "A",
		"the code's stored hash":     "?code=" + handoffHash(code),
		"a made-up code":             "?code=" + strings.Repeat("A", handoffCodeLen),
		"the code under another key": "?token=" + code,
		"an SQL wildcard":            "?code=" + strings.Repeat("%25", handoffCodeLen),
	} {
		dead(what, handoffPath+c, nil)
		dead(what+", with a customer session", handoffPath+c, asSession(two.session))
	}
	// Only GET, and only that path.
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		if rec := w.do(method, address, nil, nil); rec.Code == http.StatusSeeOther || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s with a real code = %d", method, rec.Code)
		}
	}
	// None of that spent the real code.
	if s := cookieOf(w.do("GET", address, nil, nil), handler.SessionCookieName); s == "" {
		t.Fatal("wrong guesses spent the real code")
	}
	w.do("POST", "/v1/auth/logout", nil, asSession(cookieOf(w.do("GET", address, nil, nil), handler.SessionCookieName)))

	// Late: after its minute the code opens nothing, the session it was for is ended and
	// the log has the end.
	if _, err := w.central.Exec(`DELETE FROM support_log`); err != nil {
		t.Fatal(err)
	}
	w.exec(2, `DELETE FROM sessions WHERE support_by != ''`)
	late := w.signInAs(2, two.userID)
	var expires string
	if err := w.central.QueryRow(`SELECT expires_at FROM support_handoffs`).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if at, err := time.Parse(time.RFC3339Nano, expires); err != nil || time.Until(at) > 60*time.Second || time.Until(at) < 55*time.Second {
		t.Fatalf("the code expires %q, want 60 seconds from now", expires)
	}
	if _, err := w.central.Exec(`UPDATE support_handoffs SET expires_at = ?`, time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if supportSessions() != 1 {
		t.Fatal("no support session was started")
	}
	dead("a code past its minute", late, nil)
	dead("a code past its minute, again", late, nil)
	if n := supportSessions(); n != 0 {
		t.Errorf("a code nobody used in time left %d support sessions open", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM support_log WHERE ended_at != ''`); n != 1 {
		t.Errorf("the log does not show the unopened session as ended")
	}
	if n := w.count(`SELECT COUNT(*) FROM support_handoffs`); n != 0 {
		t.Errorf("%d expired codes are still stored", n)
	}

	// For a session that was ended meanwhile (the person revoked their sessions).
	gone := w.signInAs(2, two.userID)
	if rec := w.do("POST", "/v1/auth/sessions/revoke-all", nil, asSession(two.session)); rec.Code != http.StatusOK {
		t.Fatalf("revoke-all = %d %s", rec.Code, rec.Body)
	}
	dead("a code for a session that was revoked", gone, nil)

	// A code opens the session it was made for and no other: moved onto another session's
	// row it opens nothing, even though that session is a real "Sign in as" session.
	first := w.signInAs(2, two.userID)
	w.signInAs(1, one.userID)
	var otherHash string
	if err := w.central.QueryRow(`SELECT session_hash FROM support_handoffs WHERE org_id = 1`).Scan(&otherHash); err != nil {
		t.Fatal(err)
	}
	if _, err := w.central.Exec(`UPDATE support_handoffs SET session_hash = ?, org_id = 1 WHERE org_id = 2`, otherHash); err != nil {
		t.Fatal(err)
	}
	dead("a code whose row points at another session", first, nil)

	// The same within one organisation: the row says which session the code is for, and a
	// row that says another one opens neither.
	mine := w.signInAs(2, two.userID)
	mineHash := handoffHash(mine[strings.Index(mine, "code=")+5:])
	w.signInAs(2, two.userID)
	if _, err := w.central.Exec(`
		UPDATE support_handoffs SET session_hash = (SELECT session_hash FROM support_handoffs WHERE org_id = 2 AND code_hash != ?)
		WHERE code_hash = ?`, mineHash, mineHash); err != nil {
		t.Fatal(err)
	}
	dead("a code whose row names another session of the same account", mine, nil)
}

// Guessing is bounded: one address gets twenty tries a minute, then is turned away before
// any code is looked at, a real one included.
func TestHandoff_guessesAreBounded(t *testing.T) {
	w, _, two := consoleWorld(t)
	address := w.signInAs(2, two.userID)
	try := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://example.test"+path, nil)
		r.RemoteAddr = "203.0.113.9:4000"
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, r)
		return rec
	}
	for i := range 20 {
		if rec := try(handoffPath + "?code=" + strings.Repeat("A", handoffCodeLen)); rec.Code != http.StatusNotFound {
			t.Fatalf("guess %d = %d, want 404", i+1, rec.Code)
		}
	}
	for _, path := range []string{handoffPath + "?code=" + strings.Repeat("B", handoffCodeLen), address} {
		rec := try(path)
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Set-Cookie") != "" {
			t.Fatalf("after twenty guesses = %d, cookie %q; want 429 and none", rec.Code, rec.Header().Get("Set-Cookie"))
		}
		if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("a refused guess may be cached or sends a referrer: %v", rec.Header())
		}
	}
	// Another address is not held back by it, and the code is still good.
	if s := cookieOf(w.do("GET", address, nil, nil), handler.SessionCookieName); s == "" {
		t.Fatal("one address's guesses spent or blocked the real code for everyone")
	}
}

// A hand-off cannot be made from the public listener by anyone, and the session it yields
// is a "Sign in as" session: everything NotForSupport guards refuses it.
func TestHandoff_onlyTheConsoleMakesOne(t *testing.T) {
	w, one, two := consoleWorld(t)
	for who, headers := range map[string]map[string]string{
		"nobody":                              nil,
		"the operator's own customer session": asSession(one.session),
		"the operator's API key":              asKey(one.apiKey),
		"the customer themself":               asSession(two.session),
		"the customer's API key":              asKey(two.apiKey),
		"the customer's AI-app token":         asKey(two.tag + "-access"),
		"the operator's login, sent publicly": asLogin(operatorLogin, ownPage),
	} {
		for _, path := range []string{personPath(2, two.userID, "support"), "/v1/console/support", handoffPath, "/support/start", "/support"} {
			rec := w.do("POST", path, map[string]any{"organisation": 2, "user_id": two.userID}, headers)
			if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s: public POST %s = %d", who, path, rec.Code)
			}
			if strings.Contains(rec.Body.String(), "code=") || rec.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s: public POST %s handed something out: %s", who, path, rec.Body)
			}
		}
	}
	var sessions int
	if err := w.org(2).db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE support_by != ''`).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("%d support sessions were started from the public listener (%v)", sessions, err)
	}
	if n := w.count(`SELECT COUNT(*) FROM support_handoffs`) + w.count(`SELECT COUNT(*) FROM support_log`); n != 0 {
		t.Fatalf("the public listener wrote %d hand-off or log rows", n)
	}
	// On the console's listener it needs the operator, from the console's own page.
	if rec := knockWith(w.door, "POST", personPath(2, two.userID, "support"), nil, asLogin(operatorLogin)); rec.Code != http.StatusForbidden {
		t.Errorf("sign in as without the console page's headers = %d, want 403", rec.Code)
	}
	if rec := knockWith(w.door, "POST", personPath(2, two.userID, "support"), nil, asLogin("someone-else@example.com", ownPage)); rec.Code != http.StatusNotFound {
		t.Errorf("sign in as by someone else = %d, want 404", rec.Code)
	}
	if n := w.count(`SELECT COUNT(*) FROM support_log`); n != 0 {
		t.Fatalf("refused starts were logged or started: %d", n)
	}
	// A person is signed in as in their own account only.
	for what, path := range map[string]string{
		"organisation 2's person through organisation 1": personPath(1, two.userID, "support"),
		"nobody":                       personPath(2, "no-such-person", "support"),
		"an account that is not there": personPath(99, two.userID, "support"),
	} {
		if rec := w.console("POST", path, why); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "code=") {
			t.Errorf("%s = %d %s, want 404", what, rec.Code, rec.Body)
		}
	}

	support := w.supportSession(2, two.userID)
	// It is that organisation's session and nothing more: no console, old or new, public
	// or over Tailscale.
	for _, p := range publicConsoleProbes(two) {
		if got := w.do(p.method, p.path, map[string]any{"organisation": 1, "user_id": one.userID}, asSession(support)); got.Code != http.StatusNotFound {
			t.Errorf("support session reached public %s %s: %d", p.method, p.path, got.Code)
		}
	}
	for _, p := range doorProbes() {
		if got := knock(w.door, p.method, p.path, asSession(support)); got.Code != http.StatusNotFound {
			t.Errorf("support session reached the console's %s %s: %d", p.method, p.path, got.Code)
		}
	}
	// Nothing that outlives the session or leaves the web admin.
	for _, p := range notForSupport(two) {
		if got := w.do(p.method, p.path, map[string]any{"name": "x"}, asSession(support)); got.Code != http.StatusForbidden {
			t.Errorf("support session: %s %s = %d, want 403: %s", p.method, p.path, got.Code, got.Body)
		}
	}
	// Connecting an AI app asks for the person's own browser session.
	if got := w.do("GET", "/oauth/authorize?response_type=code&client_id=x&redirect_uri=http://localhost/cb", nil, asSession(support)); got.Code == http.StatusOK && strings.Contains(got.Body.String(), two.email) {
		t.Errorf("support session was offered the AI-app consent page as the user")
	}
	// The person's own session is refused none of it by this rule.
	if got := w.do("PUT", "/v1/personal-links/view", map[string]any{"name": "x"}, asSession(two.session)); got.Code == http.StatusForbidden && strings.Contains(got.Body.String(), "BookMeet support") {
		t.Errorf("the person's own session was treated as a support session")
	}
}

// notForSupport is what a "Sign in as" session is refused.
func notForSupport(two *tenant) []struct{ method, path string } {
	return []struct{ method, path string }{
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
	}
}

// A start that cannot be logged does not happen.
func TestHandoff_noLogNoSession(t *testing.T) {
	w, _, two := consoleWorld(t)
	if _, err := w.central.Exec(`ALTER TABLE support_log RENAME TO support_log_away`); err != nil {
		t.Fatal(err)
	}
	rec := w.console("POST", personPath(2, two.userID, "support"), why)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "code=") {
		t.Fatalf("sign in as with no log = %d %s", rec.Code, rec.Body)
	}
	var sessions int
	if err := w.org(2).db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE support_by != ''`).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("%d support sessions exist without a log line (%v)", sessions, err)
	}
	if n := w.count(`SELECT COUNT(*) FROM support_handoffs`); n != 0 {
		t.Fatalf("%d hand-offs exist without a log line", n)
	}
}

func TestConsole_signInAsEndsAfterAnHour(t *testing.T) {
	w, _, two := consoleWorld(t)
	support := w.supportSession(2, two.userID)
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
	log := w.console("GET", "/v1/console/support/log", nil)
	if !strings.Contains(log.Body.String(), `"how":"expired"`) {
		t.Fatalf("log does not show the session as expired: %s", log.Body)
	}
}

// Signing out, or the person revoking their sessions, ends a "Sign in as" session too, and
// the log says when.
func TestConsole_signingOutIsLogged(t *testing.T) {
	w, _, two := consoleWorld(t)
	ended := func() string {
		var at string
		if err := w.central.QueryRow(`SELECT ended_at FROM support_log ORDER BY id DESC LIMIT 1`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	support := w.supportSession(2, two.userID)
	w.do("POST", "/v1/auth/logout", nil, asSession(support))
	if got := w.do("GET", "/v1/users/me", nil, asSession(support)); got.Code != http.StatusUnauthorized {
		t.Fatalf("signed out, the support session still works: %d", got.Code)
	}
	if ended() == "" {
		t.Fatal("signing out of a support session left no end in the log")
	}
	// Ending it never ends the person's own session.
	if got := w.do("GET", "/v1/users/me", nil, asSession(two.session)); got.Code != http.StatusOK {
		t.Fatalf("ending the support session ended the person's own: %d", got.Code)
	}
	support = w.supportSession(2, two.userID)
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
	w, _, two := consoleWorld(t)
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
		support := w.supportSession(2, c.as)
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

// Every route that changes something from the console needs the operator and the console's
// own page, and without both it changes nothing.
func TestConsole_changesNeedTheOperatorAndTheConsolePage(t *testing.T) {
	w, _, two := consoleWorld(t)
	member := w.addMember(2, "dana@bravo.example", "Dana Quill")
	w.settle()
	before := map[int64]map[string]string{1: w.snapshot(1), 2: w.snapshot(2)}
	sent := len(two.mail.messages())
	bodies := map[string]any{
		"PUT /v1/console/customers/{id}/people/{user}/flags":    map[string]any{"flag": "telegram", "state": "on"},
		"PUT /v1/console/customers/{id}/plan":                   map[string]any{"override": "pro"}, // plans_test.go
		"POST /v1/console/customers/{id}/people/{user}/reset":   nil,
		"POST /v1/console/customers/{id}/people/{user}/support": nil,
		"PUT /v1/console/flags":                                 map[string]any{"organisation": 2, "flag": "telegram", "on": true},
		"POST /v1/console/invitations":                          map[string]any{"name": "Gil", "email": "gil@example.com"},
		"POST /v1/console/invitations/withdraw":                 map[string]any{"id": 1},
		// Staff and groups: what they change is in console_staff_test.go.
		"POST /v1/console/staff":         map[string]any{"email": "gil@example.com", "group_id": 0, "overrides": map[string]bool{}},
		"PUT /v1/console/staff/{id}":     map[string]any{"group_id": 0, "overrides": map[string]bool{}},
		"DELETE /v1/console/staff/{id}":  nil,
		"POST /v1/console/groups":        map[string]any{"name": "X", "permissions": []string{}},
		"PUT /v1/console/groups/{id}":    map[string]any{"name": "X", "permissions": []string{}},
		"DELETE /v1/console/groups/{id}": nil,
		// Beta signups: what they change is in beta_queue_test.go.
		"POST /v1/console/beta/{id}/invite": nil,
		"PUT /v1/console/beta/{id}":         map[string]any{"stage": "not_now"},
		"DELETE /v1/console/beta/{id}":      nil,
	}
	staffBefore := w.staffTables()
	if rec := w.beta(nil); rec.Code != http.StatusOK {
		t.Fatalf("beta signup = %d", rec.Code)
	}
	defer func() {
		if n := w.count(`SELECT COUNT(*) FROM beta_signups WHERE stage = 'new' AND invitation_id = 0`); n != 1 {
			t.Error("refused requests changed the beta signup")
		}
	}()
	changing := 0
	for pattern, path := range tailnetInventory {
		method, _, _ := strings.Cut(pattern, " ")
		if method == "GET" {
			continue
		}
		changing++
		body, listed := bodies[pattern]
		if !listed {
			t.Errorf("%q changes something and has no body here: add it, and a test of what it changes", pattern)
			continue
		}
		path = strings.ReplaceAll(path, "/people/x/", "/people/"+member.userID+"/")
		for who, c := range map[string]struct {
			headers map[string]string
			want    int
		}{
			"the operator, not from the console's page":        {asLogin(operatorLogin), 403},
			"the operator, from another site":                  {asLogin(operatorLogin, map[string]string{"Origin": "https://evil.example", consoleWriteHeader: "1"}), 403},
			"the operator, from the customer app":              {asLogin(operatorLogin, map[string]string{"Origin": w.cfg.BaseURL, consoleWriteHeader: "1"}), 403},
			"someone else on the tailnet":                      {asLogin("someone-else@example.com", ownPage), 404},
			"a customer's session, from the console's page":    {mergeHeaders(asSession(two.session), ownPage), 404},
			"a customer's API key, from the console's page":    {mergeHeaders(asKey(two.apiKey), ownPage), 404},
			"a customer's AI-app token, from the console page": {mergeHeaders(asKey(two.tag+"-access"), ownPage), 404},
		} {
			if rec := knockWith(w.door, method, path, body, c.headers); rec.Code != c.want {
				t.Errorf("%s: %s = %d, want %d: %s", who, pattern, rec.Code, c.want, rec.Body)
			}
		}
	}
	if changing != len(bodies) {
		t.Errorf("%d routes change something, %d are listed here", changing, len(bodies))
	}
	w.settle()
	for id, was := range before {
		if diff := changed(was, w.snapshot(id)); len(diff) > 0 {
			t.Errorf("refused requests changed organisation %d: %v", id, diff)
		}
	}
	for _, table := range []string{"support_log", "support_handoffs", "console_actions", "account_flags", "account_invitations"} {
		if n := w.count(`SELECT COUNT(*) FROM ` + table); n != 0 {
			t.Errorf("refused requests wrote %d rows to %s", n, table)
		}
	}
	if n := len(two.mail.messages()); n != sent {
		t.Errorf("refused requests sent %d emails", n-sent)
	}
	if after := w.staffTables(); after != staffBefore {
		t.Errorf("refused requests changed the staff list: %s", after)
	}
}

func mergeHeaders(all ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range all {
		maps.Copy(out, m)
	}
	return out
}
