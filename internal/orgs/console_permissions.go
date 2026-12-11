package orgs

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/server"
)

// The console's permissions (owner's spec, Part F2 "Console staff and permissions").
//
// consoleAreas is the one list of them. A console area has a row there with the actions
// that make sense for it, and every route of the console is added with the permissions it
// needs (consoleMux.route). The Staff screen draws its checkboxes from the same list, so a
// new row or action appears there, unticked for everyone but the owner, who holds every
// permission there is or will be.
//
// Who a person is comes from the door (console_tailnet.go); what they may do is read from
// the central database on every request (console_staff.go). Nothing is remembered from one
// request to the next.

// consolePerm is one checkbox: "<area>.<action>".
type consolePerm string

const (
	permCustomersView     consolePerm = "customers.view"
	permContactsView      consolePerm = "contacts.view"
	permFeaturesView      consolePerm = "features.view"
	permFeaturesEdit      consolePerm = "features.edit"
	permPlansView         consolePerm = "plans.view"
	permPlansEdit         consolePerm = "plans.edit"
	permResetsSend        consolePerm = "resets.send"
	permSignInAsUse       consolePerm = "signinas.use"
	permSupportLogView    consolePerm = "supportlog.view"
	permInvitationsView   consolePerm = "invitations.view"
	permInvitationsCreate consolePerm = "invitations.create"
	permInvitationsDelete consolePerm = "invitations.delete"
	permStaffView         consolePerm = "staff.view"
	permStaffAdd          consolePerm = "staff.add"
	permStaffEdit         consolePerm = "staff.edit"
	permStaffRemove       consolePerm = "staff.remove"
	permBetaView          consolePerm = "beta.view"
	permBetaEdit          consolePerm = "beta.edit"
	permBetaDelete        consolePerm = "beta.delete"

	// onStaff is not a checkbox: it marks the few routes that need no more than being on
	// the staff list (the page itself, its built files, "who am I").
	onStaff consolePerm = "on-the-staff-list"
)

// consoleArea is one row of the permission list.
type consoleArea struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Actions []string `json:"actions"`
}

// consoleAreas is every permission there is. The order is the order on the Staff screen.
var consoleAreas = []consoleArea{
	{Key: "customers", Label: "Customers", Actions: []string{"view"}},
	{Key: "contacts", Label: "Customer contact details", Actions: []string{"view"}},
	{Key: "features", Label: "Feature switches", Actions: []string{"view", "edit"}},
	{Key: "plans", Label: "Plans and limits", Actions: []string{"view", "edit"}},
	{Key: "resets", Label: "Password resets", Actions: []string{"send"}},
	{Key: "signinas", Label: "Sign in as customer", Actions: []string{"use"}},
	{Key: "supportlog", Label: "Support log", Actions: []string{"view"}},
	{Key: "invitations", Label: "Invitations", Actions: []string{"view", "create", "delete"}},
	{Key: "beta", Label: "Beta signups", Actions: []string{"view", "edit", "delete"}},
	{Key: "staff", Label: "Staff and groups", Actions: []string{"view", "add", "edit", "remove"}},
}

// allConsolePerms is every checkbox of the list, in the list's order.
func allConsolePerms() []consolePerm {
	var out []consolePerm
	for _, a := range consoleAreas {
		for _, action := range a.Actions {
			out = append(out, consolePerm(a.Key+"."+action))
		}
	}
	return out
}

func knownConsolePerm(p consolePerm) bool { return slices.Contains(allConsolePerms(), p) }

// ownerOnlyGrant reports whether only the owner may give this permission to anyone: the
// whole "Staff and groups" row.
func ownerOnlyGrant(p consolePerm) bool { return strings.HasPrefix(string(p), "staff.") }

// consoleViewer is the member of staff making one request, as the database had them when
// the request came in.
type consoleViewer struct {
	login string
	owner bool
	holds map[consolePerm]bool
}

// can reports whether they hold a permission. The owner holds all of them.
func (v consoleViewer) can(p consolePerm) bool { return v.owner || p == onStaff || v.holds[p] }

// mayGrant reports whether they may give a permission to someone: only what they hold
// themselves, and "Staff and groups" only from the owner.
func (v consoleViewer) mayGrant(p consolePerm) bool {
	return v.owner || (v.holds[p] && !ownerOnlyGrant(p))
}

// permissions is what they hold, in the list's order.
func (v consoleViewer) permissions() []consolePerm {
	out := []consolePerm{}
	for _, p := range allConsolePerms() {
		if v.can(p) {
			out = append(out, p)
		}
	}
	return out
}

func (v consoleViewer) grantable() []consolePerm {
	out := []consolePerm{}
	for _, p := range allConsolePerms() {
		if v.mayGrant(p) {
			out = append(out, p)
		}
	}
	return out
}

// ── customer contact details ────────────────────────────────────────────────
//
// Without "Customer contact details: view" no answer of the console carries a customer's
// email address: the fields are emptied, an address typed into a name is blanked, and the
// search does not match on addresses (a search that did would give them away).

var addressInText = regexp.MustCompile(`[^\s<>()\[\]"',;:]+@[^\s<>()\[\]"',;:]+`)

// text is a customer-typed name as this viewer may read it.
func (v consoleViewer) text(s string) string {
	if v.can(permContactsView) {
		return s
	}
	return addressInText.ReplaceAllString(s, "(address hidden)")
}

// address is a customer's email address, or nothing.
func (v consoleViewer) address(s string) string {
	if v.can(permContactsView) {
		return s
	}
	return ""
}

// user is a customer's person as this viewer may read them.
func (v consoleViewer) user(u handler.SupportUser) handler.SupportUser {
	u.Name, u.Email = v.text(u.Name), v.address(u.Email)
	return u
}

// ── routes ──────────────────────────────────────────────────────────────────

type consoleViewerKey struct{}

// consoleHandlerFunc is a console route's handler: it is told who is asking.
type consoleHandlerFunc func(w http.ResponseWriter, r *http.Request, who consoleViewer)

// consoleMux is the console's route table: each pattern with the permissions it needs.
type consoleMux struct {
	*server.RouteMux
	needs map[string][]consolePerm
}

func newConsoleMux() *consoleMux {
	return &consoleMux{
		RouteMux: &server.RouteMux{ServeMux: http.NewServeMux()},
		needs:    map[string][]consolePerm{},
	}
}

// route is the one way a route is added to the console. The caller must hold every one of
// need; a route that names none, or names one that is not in the list, stops the program
// (and so every test). A request that did not come through the door has no viewer and is
// not found.
func (c *consoleMux) route(pattern string, next consoleHandlerFunc, need ...consolePerm) {
	if len(need) == 0 {
		panic("console route " + pattern + " names no permission")
	}
	for _, p := range need {
		if p != onStaff && !knownConsolePerm(p) {
			panic("console route " + pattern + " names a permission that is not in the list: " + string(p))
		}
	}
	c.needs[pattern] = need
	c.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		who, ok := r.Context().Value(consoleViewerKey{}).(consoleViewer)
		if !ok || who.login == "" {
			http.NotFound(w, r)
			return
		}
		for _, p := range need {
			if !who.can(p) {
				notAllowed(w, r)
				return
			}
		}
		next(w, r, who)
	})
}

// ServeHTTP refuses any route that was added without saying what it needs, so one slipped
// in past route() answers nobody.
func (c *consoleMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if _, pattern := c.Handler(r); pattern != "" && len(c.needs[pattern]) == 0 {
		http.NotFound(w, r)
		return
	}
	c.ServeMux.ServeHTTP(w, r)
}

// notAllowed is the answer to someone on the staff list who lacks the permission.
func notAllowed(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/v1/") {
		consoleError(w, http.StatusForbidden, "Not allowed")
		return
	}
	http.Error(w, "Not allowed", http.StatusForbidden)
}
