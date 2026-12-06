package orgs

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/calnode/calnode/internal/featureflag"
)

type flagsReply struct {
	AllAccounts map[string]bool `json:"all_accounts"`
	Accounts    []struct {
		ID  int64           `json:"id"`
		On  map[string]bool `json:"on"`
		Own map[string]bool `json:"own"`
	} `json:"accounts"`
}

func (w *world) consoleFlags(operator *tenant) flagsReply {
	w.t.Helper()
	rec := w.do("GET", "/v1/console/flags", nil, asSession(operator.session))
	if rec.Code != http.StatusOK {
		w.t.Fatalf("console flags = %d %s", rec.Code, rec.Body)
	}
	var out flagsReply
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *world) setConsoleFlag(operator *tenant, org int64, flag string, on bool) {
	w.t.Helper()
	rec := w.do("PUT", "/v1/console/flags", map[string]any{"organisation": org, "flag": flag, "on": on}, asSession(operator.session))
	if rec.Code != http.StatusOK {
		w.t.Fatalf("set %s for %d = %d %s", flag, org, rec.Code, rec.Body)
	}
}

// telegramAvailable is what organisation tn's owner is told about Telegram: a feature the
// flag withholds, read through the organisation's own API.
func (w *world) telegramAvailable(tn *tenant) bool {
	w.t.Helper()
	out := w.call(tn, "GET", "/v1/settings/assistant", nil)
	tg, _ := out["telegram"].(map[string]any)
	on, _ := tg["available"].(bool)
	return on
}

// A new organisation starts with exactly the defaults: the assistant in the owner's AI app
// (personal links are part of it) on; Telegram, chat on the booking page and the notetaker
// off, and so is sending from the owner's Gmail. Being its owner changes none of that.
func TestFlags_newOrganisationStartsWithTheDefaults(t *testing.T) {
	w, one, two := consoleWorld(t)
	want := map[string]bool{"agent_assistant": true, "telegram": false, "book_by_chat": false, "notetaker": false, "send_from_gmail": false, "links_chat": false, "zoom": false}
	if len(want) != len(featureflag.All()) {
		t.Fatalf("a flag was added: say here what a new organisation gets for it (%d flags, %d listed)", len(featureflag.All()), len(want))
	}
	got := w.consoleFlags(one)
	if len(got.Accounts) != 1 || got.Accounts[0].ID != 2 {
		t.Fatalf("accounts = %+v, want organisation 2 alone (organisation 1 keeps its own page)", got.Accounts)
	}
	for k, on := range want {
		if got.Accounts[0].On[k] != on || got.Accounts[0].Own[k] || got.AllAccounts[k] != on {
			t.Errorf("%s: on=%v own=%v all=%v, want %v with no setting of its own", k, got.Accounts[0].On[k], got.Accounts[0].Own[k], got.AllAccounts[k], on)
		}
		if w.m.flagOn(context.Background(), 2, featureflag.Key(k)) != on {
			t.Errorf("%s in force for organisation 2 is not %v", k, on)
		}
	}
	// Everything that runs on BookMeet's own AI key is off for a new organisation.
	for _, d := range featureflag.All() {
		if d.UsesBookMeetAI && w.m.flagOn(context.Background(), 2, d.Key) {
			t.Errorf("%s spends BookMeet's AI key and is on for a new organisation", d.Key)
		}
	}
	if w.telegramAvailable(two) {
		t.Error("Telegram is available to a new organisation's owner")
	}
}

// A change for all accounts reaches every organisation, including one that had its own
// setting; a change for one account stays with it.
func TestFlags_bulkChangeReachesEveryOrganisation(t *testing.T) {
	w, one, two := consoleWorld(t)
	w.setConsoleFlag(one, 0, "telegram", true)
	if !w.telegramAvailable(two) {
		t.Fatal("switched on for all accounts, Telegram is still off for organisation 2")
	}
	w.setConsoleFlag(one, 2, "telegram", false)
	if w.telegramAvailable(two) {
		t.Fatal("switched off for organisation 2, Telegram is still on there")
	}
	if got := w.consoleFlags(one); !got.AllAccounts["telegram"] || !got.Accounts[0].Own["telegram"] {
		t.Fatalf("after one account's own setting: %+v", got)
	}
	w.setConsoleFlag(one, 0, "telegram", true)
	if !w.telegramAvailable(two) {
		t.Fatal("switched on for all accounts again, organisation 2 kept its own off")
	}
	// An organisation created afterwards follows it too.
	id, err := Create(context.Background(), w.central, &w.cfg, w.secrets, "Later",
		Owner{Name: "Later Owner", Email: "later@example.com", Password: "correct-horse-battery-3"}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if !w.m.flagOn(context.Background(), id, featureflag.Telegram) || w.m.flagOn(context.Background(), id, featureflag.Notetaker) {
		t.Fatal("an organisation created later does not follow the all-accounts settings")
	}
}

// Only the operator's console changes an organisation's flags. Its own owner cannot, by
// the flags page's API or the console's; organisation 1 keeps its per-person page.
func TestFlags_onlyTheOperatorChangesThem(t *testing.T) {
	w, one, two := consoleWorld(t)
	for _, p := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/v1/feature-flags", nil},
		{"PUT", "/v1/feature-flags/telegram", map[string]any{"user_id": "", "state": "on"}},
		{"PUT", "/v1/feature-flags/telegram", map[string]any{"user_id": two.userID, "state": "on"}},
	} {
		for who, h := range map[string]map[string]string{"session": asSession(two.session), "API key": asKey(two.apiKey)} {
			if rec := w.do(p.method, p.path, p.body, h); rec.Code != http.StatusForbidden {
				t.Errorf("organisation 2's owner (%s): %s %s = %d, want 403: %s", who, p.method, p.path, rec.Code, rec.Body)
			}
		}
	}
	if w.telegramAvailable(two) {
		t.Fatal("organisation 2's owner switched Telegram on for themself")
	}
	// A switch left in the organisation's own table (from before, or written some other
	// way) is not consulted.
	w.exec(2, `INSERT INTO feature_flag_overrides (flag, user_id, state, set_by, updated_at) VALUES ('telegram', NULL, 'on', ?, '2026-01-01T00:00:00Z')`, two.userID)
	w.org(2).handler.InvalidateFlags()
	if w.telegramAvailable(two) {
		t.Fatal("a switch in organisation 2's own table switched Telegram on")
	}

	// Organisation 1 keeps its own page, and the console does not set it.
	if rec := w.do("GET", "/v1/feature-flags", nil, asSession(one.session)); rec.Code != http.StatusOK {
		t.Fatalf("organisation 1's flags page = %d %s", rec.Code, rec.Body)
	}
	if rec := w.do("PUT", "/v1/console/flags", map[string]any{"organisation": 1, "flag": "telegram", "on": false}, asSession(one.session)); rec.Code != http.StatusBadRequest {
		t.Fatalf("console set organisation 1's flag = %d, want 400", rec.Code)
	}
	for _, bad := range []map[string]any{
		{"organisation": 99, "flag": "telegram", "on": true},
		{"organisation": 2, "flag": "nonsense", "on": true},
	} {
		if rec := w.do("PUT", "/v1/console/flags", bad, asSession(one.session)); rec.Code != http.StatusNotFound {
			t.Errorf("console set %v = %d, want 404", bad, rec.Code)
		}
	}
}
