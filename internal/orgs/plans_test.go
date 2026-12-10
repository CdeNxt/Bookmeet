package orgs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/plan"
)

// Plans and their limits (SPEC-settings-entitlements, step 1).

// setPlan gives an account a plan as the console would, without going through it.
func (w *world) setPlan(org int64, override string) {
	w.t.Helper()
	if _, err := w.m.central.Exec(`
		INSERT INTO account_plans (org_id, override, set_by, updated_at) VALUES (?, ?, 'test', ?)
		ON CONFLICT (org_id) DO UPDATE SET override = excluded.override`, org, override, now()); err != nil {
		w.t.Fatal(err)
	}
	w.m.forgetPlans()
}

// newLink makes a personal link the way an AI app does, for a guest named after n.
func (w *world) newLink(tn *tenant, n int) toolResult {
	w.t.Helper()
	day := time.Now().UTC().AddDate(0, 0, 5).Format("2006-01-02")
	return w.tool(tn.apiKey, "create_personal_link", map[string]any{
		"guest_name": fmt.Sprintf("%s guest %d", tn.secret, n), "event_type": tn.slug,
		"windows": []map[string]any{{"date": day, "start": "10:00", "end": "12:00"}},
	})
}

func (w *world) activeLinks(org int64) int {
	w.t.Helper()
	var n int
	if err := w.org(org).db.QueryRow(`SELECT COUNT(*) FROM personal_links WHERE status IN ('open','proposed','followup','claiming')`).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

const freeLinkWords = "the Free plan allows"

// The first time plans are deployed, every account there already is becomes Pro, recorded;
// one made afterwards is Free. It happens once.
func TestPlans_existingAccountsBeginAsPro(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	layout := Layout{DatabaseURL: filepath.Join(dir, "calnode.db"), DataDir: dir}

	// A central database from before plans: three accounts.
	old, err := db.Open(layout.CentralPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(centralSchema + consoleSchema); err != nil {
		t.Fatal(err)
	}
	for id, name := range map[int64]string{1: "First", 2: "Beta Two", 3: "Beta Three"} {
		if _, err := old.Exec(`INSERT INTO organisations (id, name, ready, created_at) VALUES (?, ?, 1, ?)`, id, name, now()); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	central, err := OpenCentral(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	overrides := func() map[int64]string {
		out := map[int64]string{}
		rows, err := central.Query(`SELECT org_id, override FROM account_plans`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var o string
			_ = rows.Scan(&id, &o)
			out[id] = o
		}
		return out
	}
	got := overrides()
	if len(got) != 2 || got[2] != "pro" || got[3] != "pro" {
		t.Fatalf("after plans began: %v; want accounts 2 and 3 Pro, the operator's own not listed", got)
	}
	var logged int
	_ = central.QueryRow(`SELECT COUNT(*) FROM console_actions WHERE action = 'account_plan' AND after_state = 'pro' AND operator = ?`, betaPlansBy).Scan(&logged)
	if logged != 2 {
		t.Errorf("recorded %d plan changes; want 2", logged)
	}

	// An account made afterwards has no row: Free. Opening again changes nothing.
	if _, err := central.Exec(`INSERT INTO organisations (id, name, ready, created_at) VALUES (4, 'New', 1, ?)`, now()); err != nil {
		t.Fatal(err)
	}
	central.Close()
	central, err = OpenCentral(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer central.Close()
	if got := overrides(); len(got) != 2 || got[4] != "" {
		t.Errorf("after a restart: %v; want the new account left Free", got)
	}
	_ = central.QueryRow(`SELECT COUNT(*) FROM console_actions WHERE action = 'account_plan'`).Scan(&logged)
	if logged != 2 {
		t.Errorf("recorded %d plan changes after a restart; want still 2", logged)
	}
}

func TestPlans_operatorsOwnAccountIsAlwaysPro(t *testing.T) {
	w, _, _ := consoleWorld(t)
	if p := w.m.planOf(context.Background(), DefaultOrg); p.Plan != plan.Pro || p.Limits != plan.Unlimited {
		t.Errorf("organisation 1 = %+v; want Pro, unlimited", p)
	}
	if rec := w.console("PUT", "/v1/console/customers/1/plan", map[string]any{"override": "free"}); rec.Code != http.StatusBadRequest {
		t.Errorf("setting organisation 1's plan = %d; want 400", rec.Code)
	}
	if p := w.m.planOf(context.Background(), 2); p.Plan != plan.Free || p.Limits.ActiveLinks != 10 || p.Limits.Calendars != 1 {
		t.Errorf("a new account = %+v; want Free, 10 links, 1 calendar", p)
	}
}

// A Free account is refused its 11th active link with a plain sentence; switched to Pro in
// the console it is not, at once; switched back, only new ones are refused, and every link
// it has keeps working.
func TestPlans_freeAccountsEleventhLink(t *testing.T) {
	w, _, two := consoleWorld(t)
	if n := w.activeLinks(two.id); n != 1 {
		t.Fatalf("the fixture's account has %d active links; want 1", n)
	}
	for i := 2; i <= 10; i++ {
		if res := w.newLink(two, i); res.isError {
			t.Fatalf("link %d: %s", i, res.text)
		}
	}
	res := w.newLink(two, 11)
	if !res.isError || !strings.Contains(res.text, freeLinkWords) {
		t.Fatalf("11th link: error %t, %s; want refused with %q", res.isError, res.text, freeLinkWords)
	}
	if n := w.activeLinks(two.id); n != 10 {
		t.Fatalf("active after the refusal = %d; want 10", n)
	}
	// The AI app is told the sentence and nothing else.
	_, out, _ := w.rpc(two.apiKey, "tools/call", map[string]any{"name": "create_personal_link", "arguments": map[string]any{
		"guest_name": two.secret + " guest 11b", "event_type": two.slug,
		"windows": []map[string]any{{"date": time.Now().UTC().AddDate(0, 0, 5).Format("2006-01-02"), "start": "10:00", "end": "12:00"}},
	}})
	result, _ := out["result"].(map[string]any)
	content, _ := result["content"].([]any)
	const sentence = "No link was made: you have 10 active personal links, the most the Free plan allows. Cancel one, or wait until one is booked or runs out, then try again."
	if len(content) != 1 || content[0].(map[string]any)["text"] != sentence {
		t.Errorf("the AI app was told %v; want exactly %q", content, sentence)
	}
	// Replacing one of the ten at the limit still works: it is not one more.
	if res := w.tool(two.apiKey, "create_personal_link", map[string]any{
		"guest_name": two.secret + " friend", "event_type": two.slug, "replaces_link_id": two.linkID,
		"windows": []map[string]any{{"date": time.Now().UTC().AddDate(0, 0, 6).Format("2006-01-02"), "start": "10:00", "end": "12:00"}},
	}); res.isError {
		t.Errorf("new times on a link at the limit: %s", res.text)
	}

	// The console switches it to Pro: at once, no limit.
	if rec := w.console("PUT", "/v1/console/customers/2/plan", map[string]any{"override": "pro", "note": "test"}); rec.Code != http.StatusOK {
		t.Fatalf("set Pro = %d %s", rec.Code, rec.Body)
	}
	for i := 11; i <= 12; i++ {
		if res := w.newLink(two, i); res.isError {
			t.Fatalf("Pro, link %d: %s", i, res.text)
		}
	}
	// And back to Free: refused one more, keeps all twelve, and each still opens.
	if rec := w.console("PUT", "/v1/console/customers/2/plan", map[string]any{"override": "free"}); rec.Code != http.StatusOK {
		t.Fatalf("set Free = %d %s", rec.Code, rec.Body)
	}
	// Told what it really has, not the limit.
	if res := w.newLink(two, 13); !res.isError || !strings.Contains(res.text, "you have 12 active personal links, and the Free plan allows 10.") {
		t.Errorf("Free again, 13th: %s; want refused, counting the 12 it has", res.text)
	}
	if n := w.activeLinks(two.id); n != 12 {
		t.Errorf("active after going back to Free = %d; want all 12 kept", n)
	}
	if rec := w.do("GET", "/i/"+two.linkToken, nil, nil); rec.Code != http.StatusOK {
		t.Errorf("a link's page over the limit = %d; want it still working", rec.Code)
	}
	// Recorded, with what it was.
	if n := w.count(`SELECT COUNT(*) FROM console_actions WHERE action = 'account_plan' AND org_id = 2`); n != 2 {
		t.Errorf("plan changes recorded = %d; want 2", n)
	}
	// One-off: this account alone may have 13.
	if rec := w.console("PUT", "/v1/console/customers/2/plan", map[string]any{"override": "free", "links": 13}); rec.Code != http.StatusOK {
		t.Fatalf("own limit = %d %s", rec.Code, rec.Body)
	}
	if res := w.newLink(two, 13); res.isError {
		t.Errorf("own limit of 13, 13th: %s", res.text)
	}
	if res := w.newLink(two, 14); !res.isError {
		t.Error("own limit of 13, 14th was made")
	}
}

// A Free account with a calendar is refused a second, before it is sent to Google, and by
// CalDAV; a reconnection is not refused; Pro is not refused.
func TestPlans_freeAccountsSecondCalendar(t *testing.T) {
	w, _, two := consoleWorld(t)
	w.call(two, "PATCH", "/v1/settings/google", map[string]any{"client_id": "test-client", "client_secret": "test-secret"})
	connect := func(query string) *url.URL {
		t.Helper()
		rec := w.do("GET", "/v1/calendar/connect"+query, nil, asSession(two.session))
		to, err := url.Parse(rec.Header().Get("Location"))
		if rec.Code != http.StatusFound || err != nil {
			t.Fatalf("connect%s = %d %s", query, rec.Code, rec.Body)
		}
		return to
	}
	if to := connect(""); to.Path != "/admin/settings/calendars" || to.Query().Get("limit") != "calendars" {
		t.Errorf("second calendar went to %s; want back to the calendar page with the limit", to)
	}
	if to := connect("?reconnect=" + two.connectionID); to.Query().Get("state") == "" {
		t.Errorf("reconnecting the account it has went to %s; want the provider", to)
	}
	if to := connect("?reconnect=not-a-connection"); to.Query().Get("limit") != "calendars" {
		t.Errorf("reconnect naming nothing went to %s; want refused", to)
	}
	caldav := w.do("POST", "/v1/calendar/caldav/connect", map[string]any{
		"server_url": "https://caldav.example.invalid", "username": "new@example.com", "app_password": "x",
	}, asSession(two.session))
	if caldav.Code != http.StatusForbidden || !strings.Contains(caldav.Body.String(), "plan_limit") {
		t.Errorf("CalDAV second calendar = %d %s; want 403 plan_limit", caldav.Code, caldav.Body)
	}
	status := w.do("GET", "/v1/calendar/status", nil, asSession(two.session))
	if !strings.Contains(status.Body.String(), `"limit_reached":"The Free plan connects one calendar account`) {
		t.Errorf("calendar status does not say the limit is reached: %s", status.Body)
	}

	w.setPlan(two.id, "pro")
	if to := connect(""); to.Query().Get("state") == "" {
		t.Errorf("Pro, second calendar went to %s; want the provider", to)
	}
	status = w.do("GET", "/v1/calendar/status", nil, asSession(two.session))
	if strings.Contains(status.Body.String(), "limit_reached") {
		t.Errorf("Pro, calendar status says limit reached: %s", status.Body)
	}
	// The calendar it has keeps working on Free.
	w.setPlan(two.id, "free")
	var n int
	_ = w.org(two.id).db.QueryRow(`SELECT COUNT(*) FROM calendar_connections`).Scan(&n)
	if n != 1 {
		t.Errorf("calendar connections = %d; want the one it had", n)
	}
}

// The console shows the plan, its limits and the account's use of them only to someone who
// may see plans; changing it needs "Plans and limits: edit".
func TestPlans_consoleNeedsItsOwnPermission(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.addStaff("viewer@example.com", 0, permCustomersView, permPlansView)
	w.addStaff("blind@example.com", 0, permCustomersView)

	var page struct {
		Plan *struct {
			Plan   string `json:"plan"`
			Source string `json:"source"`
			Usage  struct {
				ActiveLinks int `json:"active_links"`
				Calendars   int `json:"calendars"`
			} `json:"usage"`
			Limits plan.Limits `json:"limits"`
		} `json:"plan"`
	}
	rec := w.as("viewer@example.com", "GET", "/v1/console/customers/2", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || page.Plan == nil {
		t.Fatalf("viewer's page has no plan: %d %s", rec.Code, rec.Body)
	}
	if page.Plan.Plan != "free" || page.Plan.Source != "default" || page.Plan.Usage.ActiveLinks != 1 || page.Plan.Usage.Calendars != 1 || page.Plan.Limits.ActiveLinks != 10 {
		t.Errorf("plan on the page = %+v", page.Plan)
	}
	if rec := w.as("viewer@example.com", "PUT", "/v1/console/customers/2/plan", map[string]any{"override": "pro"}); rec.Code != http.StatusForbidden {
		t.Errorf("viewer changing the plan = %d; want 403", rec.Code)
	}
	if p := w.m.planOf(context.Background(), 2); p.Plan != plan.Free {
		t.Errorf("after the refused change the plan is %s", p.Plan)
	}
	rec = w.as("blind@example.com", "GET", "/v1/console/customers/2", nil)
	if strings.Contains(rec.Body.String(), `"plan"`) {
		t.Errorf("someone without Plans: view sees the plan: %s", rec.Body)
	}
	for _, bad := range []map[string]any{{"override": "gold"}, {"override": "pro", "links": -1}} {
		if rec := w.console("PUT", "/v1/console/customers/2/plan", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%v = %d; want 400", bad, rec.Code)
		}
	}
}
