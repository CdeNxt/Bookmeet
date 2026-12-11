package orgs

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/handler"
)

// Console staff and permissions (console_permissions.go, console_staff.go; owner's spec,
// Part F2). Every test goes through the handler the console's listener serves.

// ── helpers ─────────────────────────────────────────────────────────────────

// as is one request by a login, from the console's own page.
func (w *world) as(login, method, path string, body any) *httptest.ResponseRecorder {
	w.t.Helper()
	return knockWith(w.door, method, path, body, asLogin(login, ownPage))
}

// status is as, for just the answer's code.
func (w *world) status(login, method, path string) int {
	w.t.Helper()
	return w.as(login, method, path, nil).Code
}

func (w *world) staffPage() consoleStaffPage {
	w.t.Helper()
	rec := w.console("GET", "/v1/console/staff", nil)
	var out consoleStaffPage
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		w.t.Fatalf("staff = %d %s (%v)", rec.Code, rec.Body, err)
	}
	return out
}

func (w *world) person(email string) (staffRow, bool) {
	w.t.Helper()
	for _, p := range w.staffPage().Staff {
		if p.Email == consoleLogin(email) {
			return p, true
		}
	}
	return staffRow{}, false
}

func ticks(allowed bool, perms ...consolePerm) map[consolePerm]bool {
	out := map[consolePerm]bool{}
	for _, p := range perms {
		out[p] = allowed
	}
	return out
}

// addStaff has the owner add a person, in a group or none, with these boxes ticked.
func (w *world) addStaff(email string, group int64, perms ...consolePerm) int64 {
	w.t.Helper()
	rec := w.console("POST", "/v1/console/staff", map[string]any{"email": email, "group_id": group, "overrides": ticks(true, perms...)})
	if rec.Code != http.StatusOK {
		w.t.Fatalf("add %s = %d %s", email, rec.Code, rec.Body)
	}
	p, ok := w.person(email)
	if !ok {
		w.t.Fatalf("%s is not on the list after being added", email)
	}
	return p.ID
}

func (w *world) editStaff(id, group int64, overrides map[consolePerm]bool) {
	w.t.Helper()
	rec := w.console("PUT", fmt.Sprintf("/v1/console/staff/%d", id), map[string]any{"group_id": group, "overrides": overrides})
	if rec.Code != http.StatusOK {
		w.t.Fatalf("edit staff %d = %d %s", id, rec.Code, rec.Body)
	}
}

func (w *world) removeStaff(id int64) {
	w.t.Helper()
	if rec := w.console("DELETE", fmt.Sprintf("/v1/console/staff/%d", id), nil); rec.Code != http.StatusOK {
		w.t.Fatalf("remove staff %d = %d %s", id, rec.Code, rec.Body)
	}
}

func perms(p ...consolePerm) []consolePerm { return append([]consolePerm{}, p...) }

func (w *world) addGroup(name string, p ...consolePerm) int64 {
	w.t.Helper()
	rec := w.console("POST", "/v1/console/groups", map[string]any{"name": name, "permissions": perms(p...)})
	if rec.Code != http.StatusOK {
		w.t.Fatalf("add group %s = %d %s", name, rec.Code, rec.Body)
	}
	for _, g := range w.staffPage().Groups {
		if g.Name == name {
			return g.ID
		}
	}
	w.t.Fatalf("group %s is not listed after being made", name)
	return 0
}

func (w *world) editGroup(id int64, name string, p ...consolePerm) {
	w.t.Helper()
	rec := w.console("PUT", fmt.Sprintf("/v1/console/groups/%d", id), map[string]any{"name": name, "permissions": perms(p...)})
	if rec.Code != http.StatusOK {
		w.t.Fatalf("edit group %d = %d %s", id, rec.Code, rec.Body)
	}
}

// staffTables is everything the staff list holds, for "nothing changed".
func (w *world) staffTables() string {
	w.t.Helper()
	var out strings.Builder
	for _, q := range []string{
		`SELECT id || '|' || email || '|' || is_owner || '|' || COALESCE(group_id, 0) FROM console_staff ORDER BY id`,
		`SELECT staff_id || '|' || permission || '|' || allowed FROM console_staff_overrides ORDER BY staff_id, permission`,
		`SELECT id || '|' || name FROM console_groups ORDER BY id`,
		`SELECT group_id || '|' || permission FROM console_group_permissions ORDER BY group_id, permission`,
		`SELECT id || '|' || actor || '|' || action FROM console_staff_log ORDER BY id`,
	} {
		rows, err := w.central.Query(q)
		if err != nil {
			w.t.Fatal(err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				w.t.Fatal(err)
			}
			out.WriteString(s + "\n")
		}
		_ = rows.Close()
		out.WriteString("--\n")
	}
	return out.String()
}

func allBut(without ...consolePerm) []consolePerm {
	return slices.DeleteFunc(allConsolePerms(), func(p consolePerm) bool { return slices.Contains(without, p) })
}

// ── the route table ─────────────────────────────────────────────────────────

// routeNeeds is what each route of the console needs. It is written out here so that
// changing who may use a route is a change someone has to make twice and look at.
var routeNeeds = map[string][]consolePerm{
	"GET /{$}":                          {onStaff},
	"GET /admin/console":                {onStaff},
	"GET /admin/_app/":                  {onStaff},
	"GET /admin/favicon.svg":            {onStaff},
	"GET /v1/console/whoami":            {onStaff},
	"GET /admin/console/customers/{id}": {permCustomersView},
	"GET /admin/console/staff":          {permStaffView},

	"GET /v1/console/customers":      {permCustomersView},
	"GET /v1/console/customers/{id}": {permCustomersView},
	"GET /v1/console/support/log":    {permSupportLogView},
	"GET /v1/console/flags":          {permFeaturesView},
	"GET /v1/console/invitations":    {permInvitationsView},
	"GET /v1/console/staff":          {permStaffView},

	"PUT /v1/console/customers/{id}/people/{user}/flags":    {permCustomersView, permFeaturesView, permFeaturesEdit},
	"PUT /v1/console/customers/{id}/plan":                   {permCustomersView, permPlansView, permPlansEdit},
	"POST /v1/console/customers/{id}/people/{user}/reset":   {permCustomersView, permResetsSend},
	"POST /v1/console/customers/{id}/people/{user}/support": {permCustomersView, permSignInAsUse},
	"PUT /v1/console/flags":                                 {permFeaturesView, permFeaturesEdit},
	"POST /v1/console/invitations":                          {permInvitationsView, permInvitationsCreate},
	"POST /v1/console/invitations/withdraw":                 {permInvitationsView, permInvitationsDelete},

	"POST /v1/console/staff":         {permStaffView, permStaffAdd},
	"PUT /v1/console/staff/{id}":     {permStaffView, permStaffEdit},
	"DELETE /v1/console/staff/{id}":  {permStaffView, permStaffRemove},
	"POST /v1/console/groups":        {permStaffView, permStaffEdit},
	"PUT /v1/console/groups/{id}":    {permStaffView, permStaffEdit},
	"DELETE /v1/console/groups/{id}": {permStaffView, permStaffEdit},

	"GET /admin/console/beta":  {permBetaView, permContactsView},
	"GET /v1/console/beta":     {permBetaView, permContactsView},
	"GET /v1/console/beta.csv": {permBetaView, permContactsView},

	"POST /v1/console/beta/{id}/invite": {permBetaView, permContactsView, permBetaEdit, permInvitationsCreate},
	"PUT /v1/console/beta/{id}":         {permBetaView, permContactsView, permBetaEdit},
	"DELETE /v1/console/beta/{id}":      {permBetaView, permContactsView, permBetaDelete},
}

// Every page and action of the console has a permission attached. A route added without
// one, or a permission no route or answer uses, fails here.
func TestStaff_everyRouteNamesItsPermission(t *testing.T) {
	w, _, _ := consoleWorld(t)
	routes := w.m.tailnetRoutes()
	used := map[consolePerm]bool{
		permContactsView: true, // not a route: it decides what answers carry (the contact-details test)
	}
	for _, pattern := range routes.Patterns() {
		need := routes.needs[pattern]
		if len(need) == 0 {
			t.Errorf("console route %q has no permission attached", pattern)
		}
		if !slices.Equal(need, routeNeeds[pattern]) {
			t.Errorf("console route %q needs %v; routeNeeds says %v", pattern, need, routeNeeds[pattern])
		}
		for _, p := range need {
			used[p] = true
		}
	}
	for pattern := range routeNeeds {
		if !slices.Contains(routes.Patterns(), pattern) {
			t.Errorf("routeNeeds lists %q, which is not a route", pattern)
		}
	}
	for _, p := range allConsolePerms() {
		if !used[p] {
			t.Errorf("permission %q is in the list and nothing needs it", p)
		}
	}

	// A route cannot be added without one...
	for name, add := range map[string]func(){
		"none":                    func() { routes.route("GET /v1/console/x", nil) },
		"one that does not exist": func() { routes.route("GET /v1/console/y", nil, "billing.view") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("a route naming %s was accepted", name)
				}
			}()
			add()
		}()
	}
	// ...and one slipped in past route() answers nobody, the owner included.
	routes.HandleFunc("GET /v1/console/slipped", func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusNoContent) })
	if rec := knock(w.m.tailnetDoor(routes), "GET", "/v1/console/slipped", asLogin(operatorLogin)); rec.Code != http.StatusNotFound {
		t.Errorf("a route without a permission = %d, want 404", rec.Code)
	}
}

// ── every row, allowed and refused ──────────────────────────────────────────

// For every route and every permission it needs: with everything but that box it is "Not
// allowed" and changes nothing; with only the boxes it needs it works.
func TestStaff_everyRowAllowedAndRefused(t *testing.T) {
	w, _, _ := consoleWorld(t)
	member := w.addMember(2, "dana@bravo.example", "Dana Quill")
	invite := w.console("POST", "/v1/console/invitations", map[string]any{"name": "Invitee", "email": "invitee@example.com"})
	if invite.Code != http.StatusOK {
		t.Fatalf("invite = %d %s", invite.Code, invite.Body)
	}
	victim := w.addStaff("victim@example.com", 0)
	if rec := w.beta(nil); rec.Code != http.StatusOK {
		t.Fatalf("beta signup = %d", rec.Code)
	}
	signup := w.signup("robin@example.com").ID
	editGroup := w.addGroup("To edit")
	deleteGroup := w.addGroup("To delete")

	type call struct {
		path string
		body any
		want int
	}
	flags := personPath(2, member.userID, "flags")
	calls := map[string]call{
		"GET /admin/console/customers/{id}":                     {"/admin/console/customers/2", nil, 200},
		"GET /admin/console/staff":                              {"/admin/console/staff", nil, 200},
		"GET /v1/console/customers":                             {"/v1/console/customers", nil, 200},
		"GET /v1/console/customers/{id}":                        {"/v1/console/customers/2", nil, 200},
		"GET /v1/console/support/log":                           {"/v1/console/support/log", nil, 200},
		"GET /v1/console/flags":                                 {"/v1/console/flags", nil, 200},
		"GET /v1/console/invitations":                           {"/v1/console/invitations", nil, 200},
		"GET /v1/console/staff":                                 {"/v1/console/staff", nil, 200},
		"PUT /v1/console/customers/{id}/people/{user}/flags":    {flags, map[string]any{"flag": "telegram", "state": "on"}, 200},
		"PUT /v1/console/customers/{id}/plan":                   {"/v1/console/customers/2/plan", map[string]any{"override": "pro"}, 200},
		"POST /v1/console/customers/{id}/people/{user}/reset":   {personPath(2, member.userID, "reset"), nil, 200},
		"POST /v1/console/customers/{id}/people/{user}/support": {personPath(2, member.userID, "support"), why, 200},
		"PUT /v1/console/flags":                                 {"/v1/console/flags", map[string]any{"flag": "telegram", "on": true}, 200},
		"POST /v1/console/invitations":                          {"/v1/console/invitations", map[string]any{"name": "Second", "email": "second@example.com"}, 200},
		"POST /v1/console/invitations/withdraw":                 {"/v1/console/invitations/withdraw", map[string]any{"id": 1}, 200},
		"POST /v1/console/staff":                                {"/v1/console/staff", map[string]any{"email": "added@example.com", "group_id": 0, "overrides": map[string]bool{}}, 200},
		"PUT /v1/console/staff/{id}":                            {fmt.Sprintf("/v1/console/staff/%d", victim), map[string]any{"group_id": editGroup, "overrides": map[string]bool{}}, 200},
		"DELETE /v1/console/staff/{id}":                         {fmt.Sprintf("/v1/console/staff/%d", victim), nil, 200},
		"POST /v1/console/groups":                               {"/v1/console/groups", map[string]any{"name": "Made", "permissions": []string{}}, 200},
		"PUT /v1/console/groups/{id}":                           {fmt.Sprintf("/v1/console/groups/%d", editGroup), map[string]any{"name": "Edited", "permissions": []string{}}, 200},
		"DELETE /v1/console/groups/{id}":                        {fmt.Sprintf("/v1/console/groups/%d", deleteGroup), nil, 200},
		"GET /admin/console/beta":                               {"/admin/console/beta", nil, 200},
		"GET /v1/console/beta":                                  {"/v1/console/beta", nil, 200},
		"GET /v1/console/beta.csv":                              {"/v1/console/beta.csv", nil, 200},
		"POST /v1/console/beta/{id}/invite":                     {betaPath(signup, "/invite"), nil, 200},
		"PUT /v1/console/beta/{id}":                             {betaPath(signup, ""), map[string]any{"stage": stageNotNow}, 200},
		"DELETE /v1/console/beta/{id}":                          {betaPath(signup, ""), nil, 200},
	}
	for pattern, need := range routeNeeds {
		if _, ok := calls[pattern]; !ok && need[0] != onStaff {
			t.Fatalf("no call for %q: add one, so that it is tried allowed and refused", pattern)
		}
	}
	// In the order of the route table, so that removing the victim comes after editing them.
	patterns := w.m.tailnetRoutes().Patterns()
	slices.SortStableFunc(patterns, func(a, b string) int {
		remove := func(p string) int {
			if strings.HasPrefix(p, "DELETE ") {
				return 1
			}
			return 0
		}
		return remove(a) - remove(b)
	})

	tester := w.addStaff("tester@example.com", 0)
	for _, pattern := range patterns {
		c, ok := calls[pattern]
		if !ok {
			continue
		}
		method, _, _ := strings.Cut(pattern, " ")
		need := routeNeeds[pattern]
		// Refused: everything else ticked, one needed box not.
		for _, missing := range need {
			w.editStaff(tester, 0, ticks(true, allBut(missing)...))
			w.settle()
			before := w.staffTables()
			actions, support := w.count(`SELECT COUNT(*) FROM console_actions`), w.count(`SELECT COUNT(*) FROM support_log`)
			invitations := w.count(`SELECT COUNT(*) FROM account_invitations WHERE revoked_at = ''`)
			orgs := w.snapshot(2)
			rec := w.as("tester@example.com", method, c.path, c.body)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Not allowed") {
				t.Errorf("%s without %s = %d %s, want 403 Not allowed", pattern, missing, rec.Code, rec.Body)
			}
			w.settle()
			if after := w.staffTables(); after != before {
				t.Errorf("%s without %s changed the staff list", pattern, missing)
			}
			if w.count(`SELECT COUNT(*) FROM console_actions`) != actions || w.count(`SELECT COUNT(*) FROM support_log`) != support ||
				w.count(`SELECT COUNT(*) FROM account_invitations WHERE revoked_at = ''`) != invitations || len(changed(orgs, w.snapshot(2))) != 0 {
				t.Errorf("%s without %s did something", pattern, missing)
			}
		}
		// Allowed: only what it needs.
		w.editStaff(tester, 0, ticks(true, need...))
		if rec := w.as("tester@example.com", method, c.path, c.body); rec.Code != c.want {
			t.Errorf("%s with %v = %d %s, want %d", pattern, need, rec.Code, rec.Body, c.want)
		}
	}

	// With no box at all, being on the list still opens the page, and nothing else.
	w.editStaff(tester, 0, map[consolePerm]bool{})
	for _, path := range []string{"/admin/console", "/v1/console/whoami", "/admin/favicon.svg"} {
		if got := w.status("tester@example.com", "GET", path); got != http.StatusOK {
			t.Errorf("%s with no box = %d, want 200", path, got)
		}
	}
	for pattern, c := range calls {
		method, _, _ := strings.Cut(pattern, " ")
		if got := w.as("tester@example.com", method, c.path, c.body); got.Code != http.StatusForbidden {
			t.Errorf("%s with no box = %d, want 403", pattern, got.Code)
		}
	}
}

// Feature switches for one account are acting on a customer; the answer names accounts
// only to someone who may see customers.
func TestStaff_featureSwitchesAndCustomers(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.addStaff("flags@example.com", 0, permFeaturesView, permFeaturesEdit)
	rec := w.as("flags@example.com", "GET", "/v1/console/flags", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Bravo") || !strings.Contains(rec.Body.String(), `"accounts":[]`) {
		t.Errorf("flags without Customers: view = %d %s", rec.Code, rec.Body)
	}
	one := map[string]any{"flag": "telegram", "on": true, "organisation": 2}
	if rec := w.as("flags@example.com", "PUT", "/v1/console/flags", one); rec.Code != http.StatusForbidden {
		t.Errorf("one account's switch without Customers: view = %d, want 403", rec.Code)
	}
	if n := w.count(`SELECT COUNT(*) FROM account_flags`); n != 0 {
		t.Errorf("a refused switch wrote %d flags", n)
	}
	all := map[string]any{"flag": "telegram", "on": true}
	if rec := w.as("flags@example.com", "PUT", "/v1/console/flags", all); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Bravo") {
		t.Errorf("all accounts = %d %s", rec.Code, rec.Body)
	}
}

// What one customer's page carries follows the boxes: switches only with Feature
// switches: view, the logs only with Support log: view.
func TestStaff_customerPageFollowsTheBoxes(t *testing.T) {
	w, _, two := consoleWorld(t)
	if rec := w.console("PUT", personPath(2, two.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"}); rec.Code != http.StatusOK {
		t.Fatalf("switch = %d %s", rec.Code, rec.Body)
	}
	w.supportSession(2, two.userID)
	id := w.addStaff("viewer@example.com", 0, permCustomersView)
	page := func() customerReply {
		rec := w.as("viewer@example.com", "GET", "/v1/console/customers/2", nil)
		var out customerReply
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("customer = %d %s (%v)", rec.Code, rec.Body, err)
		}
		return out
	}
	got := page()
	if len(got.People) != 1 || len(got.People[0].Features) != 0 || got.Account != nil || len(got.Log) != 0 || len(got.Actions) != 0 {
		t.Errorf("with Customers: view alone = %+v", got)
	}
	w.editStaff(id, 0, ticks(true, permCustomersView, permFeaturesView))
	if got = page(); len(got.People[0].Features) == 0 || got.Account == nil || len(got.Log) != 0 || len(got.Actions) != 0 {
		t.Errorf("with feature switches = %+v", got)
	}
	w.editStaff(id, 0, ticks(true, permCustomersView, permSupportLogView))
	if got = page(); len(got.People[0].Features) != 0 || got.Account != nil || len(got.Log) != 1 || len(got.Actions) != 1 {
		t.Errorf("with the support log = %+v", got)
	}
}

// ── groups and a person's own boxes ─────────────────────────────────────────

func TestStaff_groupChangeReachesItsMembers(t *testing.T) {
	w, _, _ := consoleWorld(t)
	group := w.addGroup("Support", permCustomersView)
	w.addStaff("ana@example.com", group)
	w.addStaff("ben@example.com", group)
	other := w.addStaff("cat@example.com", 0, permCustomersView)
	check := func(who string, customers, log int) {
		t.Helper()
		if got := w.status(who, "GET", "/v1/console/customers"); got != customers {
			t.Errorf("%s: customers = %d, want %d", who, got, customers)
		}
		if got := w.status(who, "GET", "/v1/console/support/log"); got != log {
			t.Errorf("%s: support log = %d, want %d", who, got, log)
		}
	}
	check("ana@example.com", 200, 403)
	check("ben@example.com", 200, 403)

	w.editGroup(group, "Support", permSupportLogView)
	check("ana@example.com", 403, 200)
	check("ben@example.com", 403, 200)
	check("cat@example.com", 200, 403) // not a member
	if p, _ := w.person("cat@example.com"); p.ID != other || p.GroupID != 0 {
		t.Errorf("someone outside the group = %+v", p)
	}

	// Renaming keeps what it gives.
	w.editGroup(group, "Front desk", permSupportLogView)
	check("ana@example.com", 403, 200)
	// A group that still has members cannot be deleted: the answer says so and names them,
	// and nothing changes.
	remove := fmt.Sprintf("/v1/console/groups/%d", group)
	refused := func(members ...string) {
		t.Helper()
		before := w.staffTables()
		rec := w.console("DELETE", remove, nil)
		var out struct {
			Error   string   `json:"error"`
			Members []string `json:"members"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusConflict || out.Error != "Move these people to another group first" || !slices.Equal(out.Members, members) {
			t.Errorf("delete a group with members = %d %s, want 409 naming %v", rec.Code, rec.Body, members)
		}
		if after := w.staffTables(); after != before {
			t.Errorf("a refused delete changed the list: %s", after)
		}
	}
	refused("ana@example.com", "ben@example.com")
	check("ana@example.com", 403, 200)
	ana, _ := w.person("ana@example.com")
	ben, _ := w.person("ben@example.com")
	w.editStaff(ana.ID, 0, map[consolePerm]bool{})
	refused("ben@example.com")
	// Once they have been moved it goes, and they stay on the list.
	w.editStaff(ben.ID, 0, map[consolePerm]bool{})
	if rec := w.console("DELETE", remove, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete an empty group = %d %s", rec.Code, rec.Body)
	}
	if got := w.status("ana@example.com", "GET", "/v1/console/whoami"); got != http.StatusOK {
		t.Errorf("someone moved out of a deleted group = %d, want still on the list", got)
	}
	if page := w.staffPage(); len(page.Groups) != 0 {
		t.Errorf("groups = %+v", page.Groups)
	}
	// Two groups cannot share a name, whatever the capitals.
	w.addGroup("Billing")
	if rec := w.console("POST", "/v1/console/groups", map[string]any{"name": " billing ", "permissions": []string{}}); rec.Code != http.StatusConflict {
		t.Errorf("a second group of the same name = %d", rec.Code)
	}
}

func TestStaff_aPersonsOwnBoxes(t *testing.T) {
	w, _, _ := consoleWorld(t)
	group := w.addGroup("Support", permCustomersView, permFeaturesView)
	id := w.addStaff("ana@example.com", group)
	w.addStaff("ben@example.com", group)
	// Unticked one of the group's, ticked one it lacks, and said one it already says.
	w.editStaff(id, group, map[consolePerm]bool{permFeaturesView: false, permSupportLogView: true, permCustomersView: true})
	for path, want := range map[string]int{"/v1/console/customers": 200, "/v1/console/flags": 403, "/v1/console/support/log": 200} {
		if got := w.status("ana@example.com", "GET", path); got != want {
			t.Errorf("ana %s = %d, want %d", path, got, want)
		}
	}
	if got := w.status("ben@example.com", "GET", "/v1/console/flags"); got != 200 {
		t.Errorf("ben, with no boxes of his own = %d", got)
	}
	// Only what differs from the group is kept, which is what the screen marks.
	p, _ := w.person("ana@example.com")
	if !maps.Equal(p.Overrides, map[consolePerm]bool{permFeaturesView: false, permSupportLogView: true}) ||
		!slices.Equal(p.Permissions, []consolePerm{permCustomersView, permSupportLogView}) {
		t.Errorf("ana = %+v", p)
	}
	// When the group comes to say the same as a person's own box, it stops being their own:
	// taking it out of the group then takes it from them too.
	w.editGroup(group, "Support", permCustomersView, permFeaturesView, permSupportLogView)
	if p, _ = w.person("ana@example.com"); !maps.Equal(p.Overrides, map[consolePerm]bool{permFeaturesView: false}) {
		t.Errorf("after the group gained the box, ana's own = %v", p.Overrides)
	}
	w.editGroup(group, "Support", permCustomersView)
	if got := w.status("ana@example.com", "GET", "/v1/console/support/log"); got != 403 {
		t.Errorf("a box the group took back = %d, want 403", got)
	}
}

// ── removal ─────────────────────────────────────────────────────────────────

func TestStaff_removedPersonIsRefusedOnTheNextRequest(t *testing.T) {
	w, _, two := consoleWorld(t)
	door := w.door // the same running door throughout: nothing is restarted
	id := w.addStaff("ana@example.com", 0, permCustomersView, permSignInAsUse, permStaffView)
	if got := w.status("ana@example.com", "GET", "/v1/console/customers"); got != 200 {
		t.Fatalf("before = %d", got)
	}
	w.removeStaff(id)
	for _, p := range doorProbes() {
		rec := knock(door, p.method, p.path, asLogin("ana@example.com", ownPage))
		if rec.Code != http.StatusNotFound || rec.Body.String() != "404 page not found\n" {
			t.Errorf("removed: %s %s = %d %q, want a plain 404", p.method, p.path, rec.Code, rec.Body)
		}
	}
	if rec := w.as("ana@example.com", "POST", personPath(2, two.userID, "support"), nil); rec.Code != http.StatusNotFound {
		t.Errorf("removed: sign in as = %d", rec.Code)
	}
}

// signInAsBy starts "Sign in as" as a member of staff and returns the one-time path.
func (w *world) signInAsBy(login string, org int64, userID string) string {
	w.t.Helper()
	rec := w.as(login, "POST", personPath(org, userID, "support"), why)
	var out struct {
		Open string `json:"open"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		w.t.Fatalf("sign in as by %s = %d %s", login, rec.Code, rec.Body)
	}
	return strings.TrimPrefix(out.Open, w.cfg.BaseURL)
}

// Taking "Sign in as" away, by whatever route, also ends the sessions that person has open
// in customers' accounts. Other people's stay.
func TestStaff_losingSignInAsEndsOpenSessions(t *testing.T) {
	for name, take := range map[string]func(w *world, id, group int64){
		"removed":      func(w *world, id, _ int64) { w.removeStaff(id) },
		"unticked":     func(w *world, id, group int64) { w.editStaff(id, group, ticks(false, permSignInAsUse)) },
		"out of group": func(w *world, id, _ int64) { w.editStaff(id, 0, ticks(true, permCustomersView)) },
		"group edited": func(w *world, _, group int64) { w.editGroup(group, "Support", permCustomersView) },
	} {
		t.Run(name, func(t *testing.T) {
			w, one, two := consoleWorld(t)
			group := w.addGroup("Support", permCustomersView, permSignInAsUse)
			id := w.addStaff("ana@example.com", group)
			open := w.do("GET", w.signInAsBy("ana@example.com", 2, two.userID), nil, nil)
			session := cookieOf(open, handler.SessionCookieName)
			if session == "" {
				t.Fatalf("not opened: %d", open.Code)
			}
			waiting := w.signInAsBy("ana@example.com", 2, two.userID) // a code not yet used
			owners := w.supportSession(1, one.userID)
			if got := w.do("GET", "/v1/users/me", nil, asSession(session)); got.Code != 200 {
				t.Fatalf("before = %d", got.Code)
			}

			take(w, id, group)

			if got := w.do("GET", "/v1/users/me", nil, asSession(session)); got.Code != http.StatusUnauthorized {
				t.Errorf("their open session after = %d, want 401", got.Code)
			}
			if got := w.do("GET", waiting, nil, nil); got.Code != http.StatusNotFound || got.Header().Get("Set-Cookie") != "" {
				t.Errorf("their unused code after = %d", got.Code)
			}
			if got := w.do("GET", "/v1/users/me", nil, asSession(owners)); got.Code != 200 {
				t.Errorf("the owner's own session was ended too: %d", got.Code)
			}
			if n := w.count(`SELECT COUNT(*) FROM support_log WHERE operator = 'ana@example.com' AND ended_at = ''`); n != 0 {
				t.Errorf("the log shows %d of theirs still open", n)
			}
		})
	}
}

// ── nobody gives what they lack ─────────────────────────────────────────────

func TestStaff_nobodyGivesWhatTheyLack(t *testing.T) {
	w, _, _ := consoleWorld(t)
	strong := w.addGroup("Strong", permCustomersView, permSignInAsUse)
	admins := w.addGroup("Admins", permStaffView)
	plain := w.addGroup("Plain", permCustomersView)
	// A manager with the whole staff row and customers.
	manager := w.addStaff("manager@example.com", 0, permCustomersView, permStaffView, permStaffAdd, permStaffEdit, permStaffRemove)
	worker := w.addStaff("worker@example.com", plain)
	limited := w.addStaff("limited@example.com", strong)
	w.editStaff(limited, strong, ticks(false, permSignInAsUse))
	self := fmt.Sprintf("/v1/console/staff/%d", manager)
	workerPath := fmt.Sprintf("/v1/console/staff/%d", worker)
	person := func(email string, group int64, own map[consolePerm]bool) map[string]any {
		return map[string]any{"email": email, "group_id": group, "overrides": own}
	}
	group := func(name string, p ...consolePerm) map[string]any {
		return map[string]any{"name": name, "permissions": perms(p...)}
	}

	before := w.staffTables()
	for what, c := range map[string]struct {
		method, path string
		body         any
		says         string
	}{
		"adding someone with a box they lack":    {"POST", "/v1/console/staff", person("new@example.com", 0, ticks(true, permSupportLogView)), "you don't have"},
		"adding someone to a stronger group":     {"POST", "/v1/console/staff", person("new@example.com", strong, map[consolePerm]bool{}), "you don't have"},
		"adding someone with contact details":    {"POST", "/v1/console/staff", person("new@example.com", 0, ticks(true, permContactsView)), "you don't have"},
		"ticking a box they lack on someone":     {"PUT", workerPath, person("", plain, ticks(true, permResetsSend)), "you don't have"},
		"ticking a box they lack on themselves":  {"PUT", self, person("", 0, ticks(true, permCustomersView, permStaffView, permStaffAdd, permStaffEdit, permStaffRemove, permSignInAsUse)), "you don't have"},
		"putting themselves in a stronger group": {"PUT", self, person("", strong, ticks(true, permStaffView, permStaffEdit)), "you don't have"},
		"moving someone to a stronger group":     {"PUT", workerPath, person("", strong, map[consolePerm]bool{}), "you don't have"},
		"giving back a box unticked for someone": {"PUT", fmt.Sprintf("/v1/console/staff/%d", limited), person("", strong, map[consolePerm]bool{}), "you don't have"},
		"making a group with a box they lack":    {"POST", "/v1/console/groups", group("New", permSignInAsUse), "you don't have"},
		"adding a box they lack to a group":      {"PUT", fmt.Sprintf("/v1/console/groups/%d", plain), group("Plain", permCustomersView, permFeaturesEdit), "you don't have"},
		// Staff and groups is the owner's to give, even by someone who holds it.
		"adding someone with Staff and groups":  {"POST", "/v1/console/staff", person("new@example.com", 0, ticks(true, permStaffView)), "Only the owner"},
		"ticking Staff and groups on someone":   {"PUT", workerPath, person("", plain, ticks(true, permStaffEdit)), "Only the owner"},
		"adding someone to a group that has it": {"POST", "/v1/console/staff", person("new@example.com", admins, map[consolePerm]bool{}), "Only the owner"},
		"putting it in a new group":             {"POST", "/v1/console/groups", group("New", permStaffAdd), "Only the owner"},
		"putting it in a group":                 {"PUT", fmt.Sprintf("/v1/console/groups/%d", plain), group("Plain", permCustomersView, permStaffView), "Only the owner"},
	} {
		rec := w.as("manager@example.com", c.method, c.path, c.body)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), c.says) {
			t.Errorf("%s = %d %s, want 403 saying %q", what, rec.Code, rec.Body, c.says)
		}
	}
	if after := w.staffTables(); after != before {
		t.Errorf("refused grants changed the list:\n%s\nwas\n%s", after, before)
	}
	// A box that is not in the list is not a box.
	for _, body := range []map[string]any{
		person("new@example.com", 0, map[consolePerm]bool{"billing.view": true}),
		{"email": "new@example.com"},
		person("not an address", 0, map[consolePerm]bool{}),
	} {
		if rec := w.as("manager@example.com", "POST", "/v1/console/staff", body); rec.Code != http.StatusBadRequest {
			t.Errorf("add %v = %d, want 400", body, rec.Code)
		}
	}

	// What they may do: give what they hold, and take it away from anyone who holds no more
	// than they do (TestStaff_noActingOnSomeoneWhoHoldsMore).
	for _, c := range []struct {
		what, method, path string
		body               any
	}{
		{"adding with a box they hold", "POST", "/v1/console/staff", person("new@example.com", 0, ticks(true, permCustomersView))},
		{"adding to a group within theirs", "POST", "/v1/console/staff", person("newer@example.com", plain, map[consolePerm]bool{})},
		{"making a group within theirs", "POST", "/v1/console/groups", group("Mine", permCustomersView)},
		{"renaming a group within theirs", "PUT", fmt.Sprintf("/v1/console/groups/%d", admins), group("Leads", permStaffView)},
		{"unticking a box they hold on someone", "PUT", workerPath, person("", plain, ticks(false, permCustomersView))},
	} {
		if rec := w.as("manager@example.com", c.method, c.path, c.body); rec.Code != http.StatusOK {
			t.Errorf("%s = %d %s, want 200", c.what, rec.Code, rec.Body)
		}
	}
	you := w.as("manager@example.com", "GET", "/v1/console/staff", nil)
	var page consoleStaffPage
	_ = json.Unmarshal(you.Body.Bytes(), &page)
	if page.You.Owner || !slices.Equal(page.You.Grantable, []consolePerm{permCustomersView}) {
		t.Errorf("the screen tells the manager they may give %v", page.You.Grantable)
	}
	// Changing their own access away is allowed; the next request is without it.
	if rec := w.as("manager@example.com", "PUT", self, person("", 0, map[consolePerm]bool{})); rec.Code != http.StatusOK {
		t.Errorf("giving up their own boxes = %d %s", rec.Code, rec.Body)
	}
	if got := w.status("manager@example.com", "GET", "/v1/console/staff"); got != http.StatusForbidden {
		t.Errorf("after giving them up = %d, want 403", got)
	}
}

// ── the owner ───────────────────────────────────────────────────────────────

func TestStaff_theOwnerCannotBeRemovedOrDowngraded(t *testing.T) {
	w, _, _ := consoleWorld(t)
	group := w.addGroup("Nothing")
	w.addStaff("manager@example.com", 0, permStaffView, permStaffAdd, permStaffEdit, permStaffRemove)
	owner, ok := w.person(operatorLogin)
	if !ok || !owner.Owner || !slices.Equal(owner.Permissions, allConsolePerms()) {
		t.Fatalf("owner = %+v", owner)
	}
	path := fmt.Sprintf("/v1/console/staff/%d", owner.ID)
	before := w.staffTables()
	for _, who := range []string{operatorLogin, "manager@example.com"} {
		for what, c := range map[string]struct {
			method string
			body   any
		}{
			"remove":             {"DELETE", nil},
			"put in a group":     {"PUT", map[string]any{"group_id": group, "overrides": map[string]bool{}}},
			"untick everything":  {"PUT", map[string]any{"group_id": 0, "overrides": ticks(false, allConsolePerms()...)}},
			"untick one of them": {"PUT", map[string]any{"group_id": 0, "overrides": ticks(false, permStaffEdit)}},
		} {
			rec := w.as(who, c.method, path, c.body)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "owner cannot be changed") {
				t.Errorf("%s: %s the owner = %d %s", who, what, rec.Code, rec.Body)
			}
		}
		again := map[string]any{"email": " ALPHA@Example.com", "group_id": group, "overrides": map[string]bool{}}
		if rec := w.as(who, "POST", "/v1/console/staff", again); rec.Code != http.StatusConflict {
			t.Errorf("%s: adding the owner again = %d", who, rec.Code)
		}
	}
	if after := w.staffTables(); after != before {
		t.Errorf("the owner changed:\n%s\nwas\n%s", after, before)
	}

	// Whatever the other tables came to say about them, the owner holds everything.
	if _, err := w.central.Exec(`INSERT INTO console_staff_overrides (staff_id, permission, allowed) VALUES (?, 'staff.edit', 0)`, owner.ID); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := w.m.viewer(t.Context(), operatorLogin); err != nil || !ok || !v.can(permStaffEdit) || !v.mayGrant(permStaffEdit) {
		t.Errorf("an override took a box from the owner: %v %v %v", v, ok, err)
	}
	// There is one owner.
	if _, err := w.central.Exec(`INSERT INTO console_staff (email, is_owner, added_by, added_at, updated_at) VALUES ('x@example.com', 1, 'x', 'x', 'x')`); err == nil {
		t.Error("a second owner was stored")
	}
}

// A new row or action is the owner's at once and nobody else's until it is ticked.
func TestStaff_aNewPermissionIsOffForEveryoneButTheOwner(t *testing.T) {
	w, _, _ := consoleWorld(t)
	group := w.addGroup("Everything", allConsolePerms()...)
	w.addStaff("ana@example.com", group)
	old := consoleAreas
	t.Cleanup(func() { consoleAreas = old })
	consoleAreas = append(slices.Clone(old), consoleArea{Key: "billing", Label: "Billing", Actions: []string{"view"}})
	for login, want := range map[string]bool{operatorLogin: true, "ana@example.com": false} {
		v, ok, err := w.m.viewer(t.Context(), login)
		if err != nil || !ok || v.can("billing.view") != want {
			t.Errorf("%s holds the new box: %v, want %v (%v)", login, v.can("billing.view"), want, err)
		}
	}
	// And it is on the screen to tick.
	if page := w.staffPage(); page.Areas[len(page.Areas)-1].Key != "billing" || !slices.Contains(page.You.Grantable, "billing.view") {
		t.Errorf("the Staff screen does not offer the new row: %+v", page.Areas)
	}
}

// The owner is made once, from the setting, and a later setting does not hand the console
// to someone else.
func TestStaff_theOwnerIsMadeOnce(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.m.ensureOwner(t.Context())
	if n := w.count(`SELECT COUNT(*) FROM console_staff`); n != 1 {
		t.Fatalf("%d staff rows after two starts", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM console_staff_log WHERE actor = 'server' AND action = 'owner_created' AND target = ?`, operatorLogin); n != 1 {
		t.Errorf("the owner's creation is recorded %d times", n)
	}
	t.Setenv("BOOKMEET_OPERATOR_EMAIL", "someone-new@example.com")
	w.door = w.m.ConsoleHandler() // a restart with the new setting
	if got := w.status("someone-new@example.com", "GET", "/v1/console/whoami"); got != http.StatusNotFound {
		t.Errorf("the new address = %d, want 404", got)
	}
	if got := w.status(operatorLogin, "GET", "/v1/console/whoami"); got != http.StatusOK {
		t.Errorf("the owner on record = %d, want 200", got)
	}
}

// The owner is recorded when the service starts, from the setting as it was then.
func TestStaff_theOwnerIsRecordedAtStart(t *testing.T) {
	t.Setenv("BOOKMEET_OPERATOR_EMAIL", " Boss@Example.COM ")
	w := newWorld(t)
	if n := w.count(`SELECT COUNT(*) FROM console_staff WHERE email = 'boss@example.com' AND is_owner = 1`); n != 1 {
		t.Errorf("owner rows at start = %d", n)
	}
}

// ── the record of changes ───────────────────────────────────────────────────

func TestStaff_everyChangeIsRecorded(t *testing.T) {
	w, _, _ := consoleWorld(t)
	start := time.Now().UTC().Add(-time.Second)
	group := w.addGroup("Support", permCustomersView)
	id := w.addStaff("ana@example.com", group)
	w.editStaff(id, group, ticks(true, permSupportLogView))
	w.editStaff(id, group, ticks(true, permSupportLogView)) // saving it again changes nothing
	w.editGroup(group, "Front desk", permCustomersView, permFeaturesView)
	w.removeStaff(id)
	if rec := w.console("DELETE", fmt.Sprintf("/v1/console/groups/%d", group), nil); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d", rec.Code)
	}

	log := w.staffPage().Log // newest first
	var got []string
	for _, e := range log {
		got = append(got, e.Actor+" "+e.Action+" "+e.Target)
		if at, err := time.Parse(time.RFC3339Nano, e.At); err != nil || (e.Action != "owner_created" && at.Before(start)) {
			t.Errorf("%s: when = %q", e.Action, e.At)
		}
	}
	want := []string{
		operatorLogin + " group_deleted Front desk",
		operatorLogin + " staff_removed ana@example.com",
		operatorLogin + " group_changed Front desk",
		operatorLogin + " staff_changed ana@example.com",
		operatorLogin + " staff_added ana@example.com",
		operatorLogin + " group_created Support",
		"server owner_created " + operatorLogin,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("record =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	state := func(raw json.RawMessage) *staffState {
		if string(raw) == "null" || len(raw) == 0 {
			return nil
		}
		var s staffState
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		return &s
	}
	changedStaff := log[3]
	b, a := state(changedStaff.Before), state(changedStaff.After)
	if b == nil || a == nil || b.Group != "Support" || !slices.Equal(b.Permissions, []consolePerm{permCustomersView}) ||
		!slices.Equal(a.Permissions, []consolePerm{permCustomersView, permSupportLogView}) || !a.Differs[permSupportLogView] {
		t.Errorf("staff change: before %s after %s", changedStaff.Before, changedStaff.After)
	}
	changedGroup := log[2]
	b, a = state(changedGroup.Before), state(changedGroup.After)
	if b == nil || a == nil || b.Name != "Support" || a.Name != "Front desk" || !slices.Equal(a.Members, []string{"ana@example.com"}) ||
		!slices.Equal(a.Permissions, []consolePerm{permCustomersView, permFeaturesView}) {
		t.Errorf("group change: before %s after %s", changedGroup.Before, changedGroup.After)
	}
	if added := log[4]; state(added.Before) != nil || state(added.After) == nil {
		t.Errorf("added: before %s after %s", added.Before, added.After)
	}
	if removed := log[1]; state(removed.Before) == nil || state(removed.After) != nil {
		t.Errorf("removed: before %s after %s", removed.Before, removed.After)
	}
}

// ── addresses ───────────────────────────────────────────────────────────────

func TestStaff_addressesIgnoreCapitals(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.addStaff("  Ana.Lopez@Example.COM ", 0, permCustomersView)
	for _, login := range []string{"ana.lopez@example.com", "ANA.LOPEZ@EXAMPLE.COM"} {
		if got := w.status(login, "GET", "/v1/console/customers"); got != http.StatusOK {
			t.Errorf("%s = %d", login, got)
		}
	}
	again := map[string]any{"email": "ana.lopez@example.com", "group_id": 0, "overrides": map[string]bool{}}
	if rec := w.console("POST", "/v1/console/staff", again); rec.Code != http.StatusConflict {
		t.Errorf("the same address again = %d", rec.Code)
	}
}

// However an address is typed, it is one person: stored lower case, found from any
// spelling the door gives, and held to one row by the database itself.
func TestStaff_oneRowForAnAddressInAnyCapitals(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.addStaff("  Sam@tokamaklabs.app ", 0, permCustomersView)
	if n := w.count(`SELECT COUNT(*) FROM console_staff WHERE email = 'sam@tokamaklabs.app'`); n != 1 {
		t.Fatalf("stored rows = %d", n)
	}
	if got := w.status("sam@tokamaklabs.app", "GET", "/v1/console/customers"); got != http.StatusOK {
		t.Errorf("the identity sam@tokamaklabs.app = %d, want 200", got)
	}
	for _, again := range []string{"SAM@tokamaklabs.app", "sam@TOKAMAKLABS.APP", " Sam@Tokamaklabs.App"} {
		body := map[string]any{"email": again, "group_id": 0, "overrides": map[string]bool{}}
		if rec := w.console("POST", "/v1/console/staff", body); rec.Code != http.StatusConflict {
			t.Errorf("adding %q again = %d %s, want 409", again, rec.Code, rec.Body)
		}
	}
	if _, err := w.central.Exec(`INSERT INTO console_staff (email, added_by, added_at, updated_at) VALUES ('SAM@tokamaklabs.app', 'x', 'x', 'x')`); err == nil {
		t.Error("the database took a second row for the same address")
	}
}

// Rows written before addresses were held to one form are lower-cased when the database is
// opened; two that turn out to be the same person stop the start, and nothing is changed.
func TestStaff_addressesAreLowercasedWhenTheDatabaseIsOpened(t *testing.T) {
	oldDatabase := func(emails ...string) (Layout, *sql.DB) {
		l := Layout{DatabaseURL: filepath.Join(t.TempDir(), "calnode.db")}
		old, err := db.Open(l.CentralPath())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = old.Close() })
		if _, err := old.Exec(staffSchema); err != nil {
			t.Fatal(err)
		}
		for _, e := range emails {
			if _, err := old.Exec(`INSERT INTO console_staff (email, added_by, added_at, updated_at) VALUES (?, 'x', 'x', 'x')`, e); err != nil {
				t.Fatal(err)
			}
		}
		return l, old
	}
	stored := func(q *sql.DB) (out []string) {
		rows, err := q.Query(`SELECT email FROM console_staff ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var e string
			if err := rows.Scan(&e); err != nil {
				t.Fatal(err)
			}
			out = append(out, e)
		}
		return out
	}

	l, _ := oldDatabase(" Sam@Tokamaklabs.App ", "jo@tokamaklabs.app")
	for range 2 { // and opening it again changes nothing
		central, err := OpenCentral(t.Context(), l)
		if err != nil {
			t.Fatal(err)
		}
		if got := stored(central); !slices.Equal(got, []string{"sam@tokamaklabs.app", "jo@tokamaklabs.app"}) {
			t.Errorf("after opening = %q", got)
		}
		_ = central.Close()
	}

	l, old := oldDatabase("Pat@tokamaklabs.app", "pat@tokamaklabs.app")
	central, err := OpenCentral(t.Context(), l)
	if err == nil {
		_ = central.Close()
		t.Fatal("two rows for one address were accepted")
	}
	if !strings.Contains(err.Error(), "rows 1 and 2 are the same address") {
		t.Errorf("error = %v", err)
	}
	if got := stored(old); !slices.Equal(got, []string{"Pat@tokamaklabs.app", "pat@tokamaklabs.app"}) {
		t.Errorf("a refused start changed the rows: %q", got)
	}
}

// Nobody but the owner acts on a person or group that holds a box they do not.
func TestStaff_noActingOnSomeoneWhoHoldsMore(t *testing.T) {
	w, _, _ := consoleWorld(t)
	strong := w.addGroup("Strong", permCustomersView, permSignInAsUse)
	unused := w.addGroup("Unused", permSignInAsUse)
	plain := w.addGroup("Plain", permCustomersView)
	managerBoxes := []consolePerm{permCustomersView, permStaffView, permStaffAdd, permStaffEdit, permStaffRemove}
	w.addStaff("manager@example.com", 0, managerBoxes...)
	peer := w.addStaff("peer@example.com", 0, managerBoxes...)
	senior := w.addStaff("senior@example.com", strong)
	// In a group within the manager's reach, but with more of their own.
	w.addStaff("extra@example.com", plain, permSignInAsUse)

	seniorPath := fmt.Sprintf("/v1/console/staff/%d", senior)
	groupPath := func(id int64) string { return fmt.Sprintf("/v1/console/groups/%d", id) }
	person := func(group int64) map[string]any {
		return map[string]any{"group_id": group, "overrides": map[string]bool{}}
	}
	group := func(name string, p ...consolePerm) map[string]any {
		return map[string]any{"name": name, "permissions": perms(p...)}
	}
	cases := []struct {
		what, method, path string
		body               any
	}{
		{"taking a box from someone above", "PUT", seniorPath, person(plain)},
		{"saving someone above unchanged", "PUT", seniorPath, person(strong)},
		{"removing someone above", "DELETE", seniorPath, nil},
		{"renaming a group with more", "PUT", groupPath(strong), group("Renamed", permCustomersView, permSignInAsUse)},
		{"taking the extra box out of it", "PUT", groupPath(strong), group("Strong", permCustomersView)},
		{"deleting an empty group with more", "DELETE", groupPath(unused), nil},
		{"deleting a group with more and members", "DELETE", groupPath(strong), nil},
		{"changing a member above through their group", "PUT", groupPath(plain), group("Plain")},
	}
	before := w.staffTables()
	for _, c := range cases {
		rec := w.as("manager@example.com", c.method, c.path, c.body)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "permission you don't have: Sign in as customer: use") {
			t.Errorf("%s = %d %s, want 403", c.what, rec.Code, rec.Body)
		}
	}
	if after := w.staffTables(); after != before {
		t.Errorf("refused changes changed the list:\n%s\nwas\n%s", after, before)
	}
	// Someone level with them, and a rename that changes nobody's access, are fine.
	for _, c := range []struct {
		what, method, path string
		body               any
	}{
		{"renaming a group whose member holds more", "PUT", groupPath(plain), group("Everyday", permCustomersView)},
		{"editing a peer", "PUT", fmt.Sprintf("/v1/console/staff/%d", peer), person(plain)},
		{"removing a peer", "DELETE", fmt.Sprintf("/v1/console/staff/%d", peer), nil},
	} {
		if rec := w.as("manager@example.com", c.method, c.path, c.body); rec.Code != http.StatusOK {
			t.Errorf("%s = %d %s, want 200", c.what, rec.Code, rec.Body)
		}
	}
	// The owner is above everyone.
	w.editStaff(senior, plain, map[consolePerm]bool{})
	w.removeStaff(senior)
	w.editGroup(strong, "Renamed", permCustomersView)
	for _, id := range []int64{strong, unused} {
		if rec := w.console("DELETE", groupPath(id), nil); rec.Code != http.StatusOK {
			t.Errorf("the owner deleting group %d = %d %s", id, rec.Code, rec.Body)
		}
	}
}

// When the setting names someone else than the owner on record, the record stands and the
// owner is told; nobody else is.
func TestStaff_theOwnerIsToldWhenTheSettingDiffers(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.addStaff("ana@example.com", 0, permStaffView)
	differs := func(login string) bool {
		t.Helper()
		rec := w.as(login, "GET", "/v1/console/whoami", nil)
		var out struct {
			Differs *bool `json:"owner_setting_differs"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.Differs == nil {
			t.Fatalf("whoami %s = %d %s", login, rec.Code, rec.Body)
		}
		return *out.Differs
	}
	if differs(operatorLogin) {
		t.Error("told while the setting names the owner")
	}
	t.Setenv("BOOKMEET_OPERATOR_EMAIL", " ALPHA@Example.com ")
	if differs(operatorLogin) {
		t.Error("told over capitals and spaces alone")
	}
	for _, other := range []string{"someone-new@example.com", "ana@example.com"} {
		t.Setenv("BOOKMEET_OPERATOR_EMAIL", other)
		w.door = w.m.ConsoleHandler() // a restart with the new setting
		if !differs(operatorLogin) {
			t.Errorf("setting %s: the owner is not told", other)
		}
		if differs("ana@example.com") {
			t.Errorf("setting %s: someone who is not the owner is told", other)
		}
	}
	// The record stands: the address in the setting has not become the owner.
	if p, _ := w.person(operatorLogin); !p.Owner {
		t.Error("the owner on record changed")
	}
	if p, _ := w.person("ana@example.com"); p.Owner {
		t.Error("the address in the setting became an owner")
	}
}

// The same list stands behind production's door.
func TestStaff_theCloudflareDoorUsesTheSameList(t *testing.T) {
	w, _, _ := consoleWorld(t)
	team := newCFTeam(t)
	door := team.door(t, w)
	stamp := withToken(team.good("Ana@Example.com").String())
	get := func(path string) int { return knock(door, "GET", path, stamp).Code }
	if got := get("/v1/console/whoami"); got != http.StatusNotFound {
		t.Fatalf("a good stamp for someone not on the list = %d, want 404", got)
	}
	id := w.addStaff("ana@example.com", 0, permCustomersView)
	if got := get("/v1/console/customers"); got != http.StatusOK {
		t.Errorf("once added = %d", got)
	}
	if got := get("/v1/console/staff"); got != http.StatusForbidden {
		t.Errorf("without the box = %d, want 403", got)
	}
	w.removeStaff(id)
	if got := get("/v1/console/customers"); got != http.StatusNotFound {
		t.Errorf("once removed = %d, want 404", got)
	}
}

// Who is asking is the email inside Cloudflare's signed token and nothing else: no header
// or cookie that merely says so counts, with or without a good token beside it.
func TestStaff_identityIsOnlyTheSignedOne(t *testing.T) {
	w, one, _ := consoleWorld(t)
	team := newCFTeam(t)
	door := team.door(t, w)
	claims := map[string]string{
		"Cf-Access-Authenticated-User-Email": operatorLogin,
		tailnetLoginHeader:                   operatorLogin,
		"X-Forwarded-Email":                  operatorLogin,
		"X-Forwarded-User":                   operatorLogin,
		"Cookie":                             "CF_Authorization=" + team.good(operatorLogin).String() + "; " + handler.SessionCookieName + "=" + one.session,
	}
	if rec := knock(door, "GET", "/v1/console/whoami", claims); rec.Code != http.StatusNotFound {
		t.Errorf("headers and cookies without a signed token = %d, want 404", rec.Code)
	}
	stranger := withToken(team.good("stranger@example.com").String(), claims)
	if rec := knock(door, "GET", "/v1/console/whoami", stranger); rec.Code != http.StatusNotFound {
		t.Errorf("a stranger's token beside the owner's name = %d, want 404", rec.Code)
	}
	w.addStaff("ana@example.com", 0)
	rec := knock(door, "GET", "/v1/console/whoami", withToken(team.good("ANA@Example.com").String(), claims))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"login":"ana@example.com"`) || !strings.Contains(rec.Body.String(), `"owner":false`) {
		t.Errorf("ana's token beside the owner's name = %d %s, want ana", rec.Code, rec.Body)
	}
	// And the console never sets a cookie that could stand in for it.
	if rec.Header().Get("Set-Cookie") != "" {
		t.Error("the console set a cookie")
	}
}

// ── break-glass ─────────────────────────────────────────────────────────────

// If the staff list is broken or empty, the owner named in the setting still gets in, and
// nobody else does.
func TestStaff_breakGlass(t *testing.T) {
	only := func(t *testing.T, w *world, what string) {
		t.Helper()
		for _, path := range []string{"/v1/console/whoami", "/v1/console/customers", "/admin/console"} {
			if got := w.status(strings.ToUpper(operatorLogin), "GET", path); got != http.StatusOK {
				t.Errorf("%s: the owner in the setting, %s = %d, want 200", what, path, got)
			}
			for _, other := range []string{"ana@example.com", "someone-else@example.com"} {
				if got := w.status(other, "GET", path); got != http.StatusNotFound {
					t.Errorf("%s: %s, %s = %d, want 404", what, other, path, got)
				}
			}
		}
	}
	t.Run("a list that cannot be read", func(t *testing.T) {
		w, _, _ := consoleWorld(t)
		w.addStaff("ana@example.com", 0, permCustomersView)
		if _, err := w.central.Exec(`ALTER TABLE console_staff RENAME TO console_staff_gone`); err != nil {
			t.Fatal(err)
		}
		only(t, w, "unreadable")
		// A restart with the list still broken opens the console for them.
		if _, _, err := w.m.Console(); err != nil {
			t.Errorf("no console to break into: %v", err)
		}
		w.door = w.m.ConsoleHandler()
		only(t, w, "unreadable after a restart")
		// With no owner named in the setting there is no glass to break.
		t.Setenv("BOOKMEET_OPERATOR_EMAIL", "")
		if got := w.status(operatorLogin, "GET", "/v1/console/whoami"); got != http.StatusNotFound {
			t.Errorf("unreadable list and no setting = %d, want 404", got)
		}
	})
	// Any one of the tables the list is read from.
	for _, table := range []string{"console_staff_overrides", "console_groups", "console_group_permissions"} {
		t.Run(table+" gone", func(t *testing.T) {
			w, _, _ := consoleWorld(t)
			w.addStaff("ana@example.com", 0, permCustomersView)
			if _, err := w.central.Exec(`ALTER TABLE ` + table + ` RENAME TO gone`); err != nil {
				t.Fatal(err)
			}
			only(t, w, table+" gone")
		})
	}
	for what, damage := range map[string][]string{
		"an empty list": {`DELETE FROM console_staff_overrides`, `DELETE FROM console_staff`},
		"no owner row":  {`DELETE FROM console_staff WHERE is_owner = 1`},
	} {
		t.Run(what, func(t *testing.T) {
			w, _, _ := consoleWorld(t)
			for _, q := range damage {
				if _, err := w.central.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			only(t, w, what)
			// They are recorded as the owner again, and can put the list back.
			if p, ok := w.person(operatorLogin); !ok || !p.Owner {
				t.Errorf("the owner was not restored: %+v", p)
			}
			w.addStaff("ana@example.com", 0, permCustomersView)
			if got := w.status("ana@example.com", "GET", "/v1/console/customers"); got != http.StatusOK {
				t.Errorf("after the repair = %d", got)
			}
		})
	}
}

// ── the record of customer actions ──────────────────────────────────────────

// "Sign in as" asks for a reason, and nothing starts without one.
func TestStaff_signInAsNeedsAReason(t *testing.T) {
	w, _, two := consoleWorld(t)
	path := personPath(2, two.userID, "support")
	for what, body := range map[string]any{
		"no body":      nil,
		"no reason":    map[string]any{},
		"spaces":       map[string]any{"reason": "  \n  "},
		"far too long": map[string]any{"reason": strings.Repeat("x", maxReason+1)},
		"not a reason": map[string]any{"reason": 7},
	} {
		if rec := w.console("POST", path, body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "why") && !strings.Contains(rec.Body.String(), "reason") {
			t.Errorf("%s = %d %s, want 400", what, rec.Code, rec.Body)
		}
	}
	var sessions int
	if err := w.org(2).db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE support_by != ''`).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("%d sessions started without a reason (%v)", sessions, err)
	}
	if n := w.count(`SELECT COUNT(*) FROM support_log`); n != 0 {
		t.Fatalf("%d log lines without a reason", n)
	}
	if rec := w.console("POST", path, map[string]any{"reason": "  Their link\n  shows the wrong times  "}); rec.Code != http.StatusOK {
		t.Fatalf("with a reason = %d %s", rec.Code, rec.Body)
	}
	for _, p := range []string{"/v1/console/support/log", "/v1/console/customers/2"} {
		if body := w.console("GET", p, nil).Body.String(); !strings.Contains(body, `"reason":"Their link shows the wrong times"`) {
			t.Errorf("%s does not show the reason: %s", p, body)
		}
	}
}

// Every customer action says who, what, to whom, before, after and when; no console route
// changes or removes a line.
func TestStaff_customerActionsAreRecordedBeforeAndAfter(t *testing.T) {
	w, _, two := consoleWorld(t)
	do := func(method, path string, body any) {
		t.Helper()
		if rec := w.console(method, path, body); rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", method, path, rec.Code, rec.Body)
		}
	}
	do("PUT", personPath(2, two.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"})
	do("PUT", personPath(2, two.userID, "flags"), map[string]any{"flag": "telegram", "state": "default"})
	do("PUT", "/v1/console/flags", map[string]any{"flag": "telegram", "on": true, "organisation": 2})
	do("PUT", "/v1/console/flags", map[string]any{"flag": "telegram", "on": false})
	do("POST", "/v1/console/invitations", map[string]any{"name": "Frank", "email": "frank@invited.example"})
	do("POST", "/v1/console/invitations/withdraw", map[string]any{"id": 1})

	rows, err := w.central.Query(`SELECT operator || '|' || action || '|' || org_id || '|' || user_email || '|' || detail || '|' ||
		before_state || '|' || after_state || '|' || (at != '') FROM console_actions ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	_ = rows.Close()
	want := []string{
		operatorLogin + "|feature|2|" + two.email + "|telegram: on|default|on|1",
		operatorLogin + "|feature|2|" + two.email + "|telegram: default|on|default|1",
		operatorLogin + "|account_feature|2||telegram: on|off|on|1",
		operatorLogin + "|account_feature|0||telegram: off|off; their own: account 2 on|off|1",
		operatorLogin + "|invitation|0|frank@invited.example|invitation for Frank|none|waiting|1",
		operatorLogin + "|invitation_withdrawn|0|frank@invited.example|invitation for Frank|waiting|withdrawn|1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("record =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Withdrawing again does nothing and records nothing.
	if rec := w.console("POST", "/v1/console/invitations/withdraw", map[string]any{"id": 1}); rec.Code != http.StatusConflict {
		t.Errorf("withdraw twice = %d", rec.Code)
	}
	if n := w.count(`SELECT COUNT(*) FROM console_actions`); n != len(want) {
		t.Errorf("%d lines, want %d", n, len(want))
	}
	// What concerns no one account is shown with the log.
	body := w.console("GET", "/v1/console/support/log", nil).Body.String()
	for _, s := range []string{`"action":"invitation_withdrawn"`, `"before":"waiting"`, `"action":"account_feature"`} {
		if !strings.Contains(body, s) {
			t.Errorf("the log does not show %s: %s", s, body)
		}
	}
}

// recordLines is every line of the three records, except when a "Sign in as" ended (the
// one thing written to a line later, by the server).
func (w *world) recordLines() []string {
	w.t.Helper()
	var out []string
	for _, q := range []string{
		`SELECT 'action|' || id || '|' || operator || '|' || action || '|' || org_id || '|' || user_email || '|' || detail || '|' ||
			before_state || '|' || after_state || '|' || at FROM console_actions ORDER BY id`,
		`SELECT 'support|' || id || '|' || operator || '|' || org_id || '|' || user_email || '|' || reason || '|' || started_at FROM support_log ORDER BY id`,
		`SELECT 'staff|' || id || '|' || actor || '|' || action || '|' || target || '|' || before_state || '|' || after_state || '|' || at
			FROM console_staff_log ORDER BY id`,
	} {
		rows, err := w.central.Query(q)
		if err != nil {
			w.t.Fatal(err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				w.t.Fatal(err)
			}
			out = append(out, s)
		}
		_ = rows.Close()
	}
	return out
}

// The records only grow: whatever the owner does through any route of the console, every
// line already written is still there, as it was.
func TestStaff_noConsoleRouteEditsOrDeletesTheRecords(t *testing.T) {
	w, _, two := consoleWorld(t)
	group := w.addGroup("Support", permCustomersView)
	person := w.addStaff("ana@example.com", group)
	if rec := w.console("POST", "/v1/console/invitations", map[string]any{"name": "Frank", "email": "frank@invited.example"}); rec.Code != http.StatusOK {
		t.Fatalf("invite = %d", rec.Code)
	}
	w.supportSession(2, two.userID)
	if rec := w.console("PUT", personPath(2, two.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"}); rec.Code != http.StatusOK {
		t.Fatalf("switch = %d", rec.Code)
	}
	if rec := w.beta(nil); rec.Code != http.StatusOK {
		t.Fatalf("beta signup = %d", rec.Code)
	}
	signup := w.signup("robin@example.com").ID
	before := w.recordLines()

	bodies := map[string]any{
		"POST /v1/console/beta/{id}/invite":                     nil,
		"PUT /v1/console/beta/{id}":                             map[string]any{"stage": stageNotNow, "note": "later"},
		"DELETE /v1/console/beta/{id}":                          nil,
		"PUT /v1/console/customers/{id}/people/{user}/flags":    map[string]any{"flag": "telegram", "state": "off"},
		"PUT /v1/console/customers/{id}/plan":                   map[string]any{"override": "pro"},
		"POST /v1/console/customers/{id}/people/{user}/reset":   nil,
		"POST /v1/console/customers/{id}/people/{user}/support": why,
		"PUT /v1/console/flags":                                 map[string]any{"flag": "telegram", "on": true},
		"POST /v1/console/invitations":                          map[string]any{"name": "Gail", "email": "gail@invited.example"},
		"POST /v1/console/invitations/withdraw":                 map[string]any{"id": 1},
		"POST /v1/console/staff":                                map[string]any{"email": "new@example.com", "group_id": 0, "overrides": map[string]bool{}},
		"PUT /v1/console/staff/{id}":                            map[string]any{"group_id": 0, "overrides": map[string]bool{}},
		"DELETE /v1/console/staff/{id}":                         nil,
		"POST /v1/console/groups":                               map[string]any{"name": "Other", "permissions": []string{}},
		"PUT /v1/console/groups/{id}":                           map[string]any{"name": "Renamed", "permissions": []string{}},
		"DELETE /v1/console/groups/{id}":                        nil,
	}
	// Changes first, removals last, so that each has something to act on.
	patterns := w.m.tailnetRoutes().Patterns()
	slices.SortStableFunc(patterns, func(a, b string) int {
		return strings.Compare(fmt.Sprint(strings.HasPrefix(a, "DELETE ")), fmt.Sprint(strings.HasPrefix(b, "DELETE ")))
	})
	tried := 0
	for _, pattern := range patterns {
		method, path, _ := strings.Cut(pattern, " ")
		if method == "GET" {
			continue
		}
		body, listed := bodies[pattern]
		if !listed {
			t.Errorf("%q changes something and is not tried here", pattern)
			continue
		}
		tried++
		id := person
		if strings.Contains(path, "/groups/") {
			id = group
		}
		if strings.Contains(path, "/customers/") {
			id = 2
		}
		if strings.Contains(path, "/beta/") {
			id = signup
		}
		path = strings.NewReplacer("{id}", fmt.Sprint(id), "{user}", two.userID).Replace(path)
		if rec := w.console(method, path, body); rec.Code != http.StatusOK {
			t.Errorf("%s = %d %s", pattern, rec.Code, rec.Body)
		}
	}
	after := w.recordLines()
	for _, line := range before {
		if !slices.Contains(after, line) {
			t.Errorf("a line of the record was changed or removed: %s", line)
		}
	}
	if len(after) < len(before)+tried {
		t.Errorf("%d changes added %d lines", tried, len(after)-len(before))
	}
}

// A support log made before reasons were asked for keeps its lines when the column is added.
func TestStaff_oldLogsKeepTheirLines(t *testing.T) {
	l := Layout{DatabaseURL: filepath.Join(t.TempDir(), "calnode.db")}
	old, err := db.Open(l.CentralPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(consoleSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO support_log (operator, org_id, org_name, user_id, user_email, session_hash, started_at, expires_at)
		VALUES ('o@example.com', 1, 'A', 'u', 'u@example.com', 'h', 's', 'e')`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	for range 2 { // and opening it again changes nothing
		central, err := OpenCentral(t.Context(), l)
		if err != nil {
			t.Fatal(err)
		}
		var operator, reason string
		if err := central.QueryRow(`SELECT operator, reason FROM support_log`).Scan(&operator, &reason); err != nil || operator != "o@example.com" || reason != "" {
			t.Errorf("old line = %q %q (%v)", operator, reason, err)
		}
		_ = central.Close()
	}
}

// ── customer contact details ────────────────────────────────────────────────

// Without "Customer contact details: view", nothing the console answers carries a
// customer's address, and a search cannot be used to find one out.
func TestStaff_contactDetailsAreHidden(t *testing.T) {
	w, _, two := consoleWorld(t)
	member := w.addMember(2, "dana@bravo.example", "Dana Quill")
	// Someone whose name is an address, and an account named after one.
	w.addMember(2, "eve@bravo.example", "eve@bravo.example")
	if _, err := w.central.Exec(`UPDATE organisations SET name = 'Bravo (owner@bravo.example)' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if rec := w.console("POST", "/v1/console/invitations", map[string]any{"name": "Frank", "email": "frank@invited.example"}); rec.Code != http.StatusOK {
		t.Fatalf("invite = %d", rec.Code)
	}
	if rec := w.console("PUT", personPath(2, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "on"}); rec.Code != http.StatusOK {
		t.Fatalf("switch = %d", rec.Code)
	}
	w.supportSession(2, member.userID)
	id := w.addStaff("ana@example.com", 0, allBut(permContactsView)...)

	secrets := []string{two.email, member.email, "eve@bravo", "owner@bravo", "frank@invited", "@bravo.example"}
	clean := func(what string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d %s", what, rec.Code, rec.Body)
		}
		for _, s := range secrets {
			if strings.Contains(rec.Body.String(), s) {
				t.Errorf("%s carries %q: %s", what, s, rec.Body)
			}
		}
	}
	ask := func(method, path string, body any) *httptest.ResponseRecorder {
		return w.as("ana@example.com", method, path, body)
	}
	for _, path := range []string{
		"/v1/console/whoami", "/v1/console/customers", "/v1/console/customers?q=dana", "/v1/console/customers/1",
		"/v1/console/customers/2", "/v1/console/support/log", "/v1/console/flags", "/v1/console/invitations", "/v1/console/staff",
	} {
		clean("GET "+path, ask("GET", path, nil))
	}
	// The names are still there to work with.
	if body := ask("GET", "/v1/console/customers/2", nil).Body.String(); !strings.Contains(body, "Dana Quill") || !strings.Contains(body, `"user_name":"Dana Quill"`) {
		t.Errorf("the page lost the names: %s", body)
	}
	clean("a feature switch", ask("PUT", personPath(2, member.userID, "flags"), map[string]any{"flag": "telegram", "state": "off"}))
	clean("an account's switch", ask("PUT", "/v1/console/flags", map[string]any{"flag": "telegram", "on": true, "organisation": 2}))
	clean("a password reset", ask("POST", personPath(2, member.userID, "reset"), nil))
	clean("sign in as", ask("POST", personPath(2, member.userID, "support"), map[string]any{"reason": "asked by dana@bravo.example"}))
	clean("an invitation", ask("POST", "/v1/console/invitations", map[string]any{"name": "Gail", "email": "gail@bravo.example"}))
	clean("a withdrawal", ask("POST", "/v1/console/invitations/withdraw", map[string]any{"id": 1}))
	// Searching by an address finds nothing: it would say whose it is.
	for _, q := range []string{"dana@bravo.example", "dana@", "@bravo", "bravo.example", two.email} {
		rec := ask("GET", "/v1/console/customers?q="+strings.ReplaceAll(q, "@", "%40"), nil)
		if !strings.Contains(rec.Body.String(), `"customers":[]`) {
			t.Errorf("search %q without contact details found %s", q, rec.Body)
		}
	}

	// With the box, they are there.
	w.editStaff(id, 0, ticks(true, allBut(permStaffView, permStaffAdd, permStaffEdit, permStaffRemove)...))
	if p, _ := w.person("ana@example.com"); !slices.Contains(p.Permissions, permContactsView) {
		t.Fatalf("ana = %+v", p)
	}
	for path, want := range map[string]string{
		"/v1/console/customers/2":              member.email,
		"/v1/console/customers?q=dana%40bravo": member.email,
		"/v1/console/support/log":              member.email,
		"/v1/console/invitations":              "frank@invited.example",
	} {
		if body := ask("GET", path, nil).Body.String(); !strings.Contains(body, want) {
			t.Errorf("with contact details, %s lacks %q: %s", path, want, body)
		}
	}
}
