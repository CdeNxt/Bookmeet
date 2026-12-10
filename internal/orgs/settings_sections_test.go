package orgs

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/uid"
)

// The settings sections are one list (spec step 5b), frontend/src/lib/settings-sections.json:
// the menu shows from it, and this test holds the server to it. A section a person cannot
// see is refused to them by the server, not only left out of the menu.

type settingsSection struct {
	Path   string   `json:"path"`
	Label  string   `json:"label"`
	Who    string   `json:"who"`    // everyone | admin | owner
	Hosted string   `json:"hosted"` // any | only | never
	Plan   string   `json:"plan"`
	When   string   `json:"when"`
	API    []string `json:"api"`
}

func loadSettingsSections(t *testing.T) []settingsSection {
	t.Helper()
	raw, err := os.ReadFile("../../frontend/src/lib/settings-sections.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Sections []settingsSection `json:"sections"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Sections) == 0 {
		t.Fatal("no settings sections")
	}
	return doc.Sections
}

func TestSettingsSections_listIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range loadSettingsSections(t) {
		if seen[s.Path] {
			t.Errorf("%s is listed twice", s.Path)
		}
		seen[s.Path] = true
		if s.Who != "everyone" && s.Who != "admin" && s.Who != "owner" {
			t.Errorf("%s: who %q", s.Path, s.Who)
		}
		if s.Hosted != "any" && s.Hosted != "only" && s.Hosted != "never" {
			t.Errorf("%s: hosted %q", s.Path, s.Hosted)
		}
		if s.Plan != "free" && s.Plan != "partly-pro" {
			t.Errorf("%s: plan %q", s.Path, s.Plan)
		}
		if len(s.API) == 0 {
			t.Errorf("%s names no API, so nothing holds the server to it", s.Path)
		}
		for _, a := range s.API {
			if _, ok := routeRules[a]; !ok {
				t.Errorf("%s: %q is not a route", s.Path, a)
			}
		}
		if _, err := os.Stat("../../frontend/src/routes/settings/" + s.Path + "/+page.svelte"); err != nil {
			t.Errorf("%s has no page: %v", s.Path, err)
		}
	}
}

// Every section's API, for the people who may and may not see it: a hosted owner, a member
// (not an admin) of the operator's organisation, and the operator's owner.
func TestSettingsSections_hiddenSectionsAreRefusedByTheServer(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	w.org(2).handler.SetHosted(true)
	member := &tenant{id: 1, userID: uid.New()}
	w.exec(1, `INSERT INTO users (id, email, name, iana_timezone) VALUES (?, 'member@alpha.example', 'Alpha Member', 'UTC')`, member.userID)
	memberSession, _ := w.signIn(member)

	for _, s := range loadSettingsSections(t) {
		for _, a := range s.API {
			method, path, _ := strings.Cut(a, " ")
			read := method == http.MethodGet

			// A hosted owner: refused what only the operator sets; reads the rest.
			rec := w.do(method, path, map[string]any{}, asSession(two.session))
			switch {
			case s.Hosted == "never" && rec.Code != http.StatusForbidden:
				t.Errorf("%s: hosted owner %s = %d, want 403: %s", s.Path, a, rec.Code, rec.Body)
			case s.Hosted != "never" && read && rec.Code != http.StatusOK:
				t.Errorf("%s: hosted owner %s = %d, want 200: %s", s.Path, a, rec.Code, rec.Body)
			}

			// A member: refused what only admins and owners see.
			rec = w.do(method, path, map[string]any{}, asSession(memberSession))
			switch {
			case s.Who != "everyone" && rec.Code != http.StatusForbidden:
				t.Errorf("%s: member %s = %d, want 403: %s", s.Path, a, rec.Code, rec.Body)
			case s.Who == "everyone" && read && rec.Code != http.StatusOK:
				t.Errorf("%s: member %s = %d, want 200: %s", s.Path, a, rec.Code, rec.Body)
			}

			// The operator's owner reads every section but the hosted-only ones.
			if read && s.Hosted != "only" {
				if rec := w.do(method, path, nil, asSession(one.session)); rec.Code != http.StatusOK {
					t.Errorf("%s: operator's owner %s = %d, want 200: %s", s.Path, a, rec.Code, rec.Body)
				}
			}
		}
	}
}
