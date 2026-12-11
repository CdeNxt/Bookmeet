package orgs

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/uid"
)

// The beta signups as a queue (beta_queue.go; SPEC-beta-queue.md).

func betaPath(id int64, more string) string { return fmt.Sprintf("/v1/console/beta/%d%s", id, more) }

// signup returns the row for an address from the console's list.
func (w *world) signup(email string) betaRow {
	w.t.Helper()
	for _, s := range w.betaList().Signups {
		if s.Email == email {
			return s
		}
	}
	w.t.Fatalf("%s is not on the list", email)
	return betaRow{}
}

// betaInvite presses Invite for an address and returns the link's path.
func (w *world) betaInvite(email string) (string, betaRow) {
	w.t.Helper()
	rec := w.console("POST", betaPath(w.signup(email).ID, "/invite"), nil)
	if rec.Code != http.StatusOK {
		w.t.Fatalf("invite %s = %d %s", email, rec.Code, rec.Body)
	}
	var out struct {
		Link   string  `json:"link"`
		Signup betaRow `json:"signup"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		w.t.Fatal(err)
	}
	u, err := url.Parse(out.Link)
	if err != nil || !strings.HasPrefix(u.Path, "/join/") {
		w.t.Fatalf("link %q", out.Link)
	}
	return u.Path, out.Signup
}

func (w *world) setStage(email, stage string) int {
	w.t.Helper()
	return w.console("PUT", betaPath(w.signup(email).ID, ""), map[string]any{"stage": stage}).Code
}

func TestBetaQueue_aPersonMovesThroughEachStage(t *testing.T) {
	w, _, _ := consoleWorld(t)
	for _, e := range []string{"robin@example.com", "sam@example.com"} {
		if rec := w.beta(map[string]any{"email": e}); rec.Code != http.StatusOK {
			t.Fatal(rec.Body)
		}
	}
	list := w.betaList()
	if list.Signups[0].Email != "robin@example.com" || list.Counts[stageNew] != 2 {
		t.Fatalf("a queue opens oldest first, all new: %+v", list)
	}

	// Invite: an invitation with their name and address, and they are Invited.
	path, row := w.betaInvite("robin@example.com")
	if row.Stage != stageInvited || row.StageAt == "" || row.Invitation == nil || row.Invitation.Status != "waiting" {
		t.Fatalf("after invite: %+v", row)
	}
	if n := w.count(`SELECT COUNT(*) FROM account_invitations WHERE email = 'robin@example.com' AND name = 'Robin Example'`); n != 1 {
		t.Fatalf("%d invitations for robin", n)
	}

	// Joined: they used the link. Nobody pressed anything.
	body := url.Values{"name": {"Robin"}, "password": {"robin-long-password-1"}, "timezone": {"UTC"}}.Encode()
	if made := w.do("POST", path, body, asForm("")); made.Code != http.StatusOK {
		t.Fatalf("join = %d %s", made.Code, made.Body)
	}
	robin := w.signup("robin@example.com")
	if robin.Stage != stageJoined || robin.Seen != stageJoined || robin.Invitation.Status != "used" {
		t.Fatalf("after joining: %+v", robin)
	}
	// They have an account, so a hand cannot put them back.
	for _, s := range []string{stageNew, stageInvited, stageNotNow} {
		if got := w.setStage("robin@example.com", s); got != http.StatusConflict {
			t.Errorf("back to %s = %d, want 409", s, got)
		}
	}
	if w.console("POST", betaPath(robin.ID, "/invite"), nil).Code != http.StatusConflict {
		t.Error("someone with an account was invited again")
	}

	// Active: a calendar connected in their account.
	var org int64
	if err := w.central.QueryRow(`SELECT org_id FROM memberships WHERE email = 'robin@example.com'`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	var user string
	if err := w.org(org).db.QueryRow(`SELECT id FROM users WHERE email = 'robin@example.com'`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	w.exec(org, `INSERT INTO calendar_connections (id, user_id, provider, access_token_enc, account_email, calendar_id) VALUES (?, ?, 'google', '', 'r@calendar.example.com', 'primary')`,
		uid.New(), user)
	robin = w.signup("robin@example.com")
	if robin.Stage != stageActive || !slices.Contains(robin.Connected, "Google Calendar") {
		t.Fatalf("after a calendar: %+v", robin)
	}
	if got := w.setStage("robin@example.com", stageJoined); got != http.StatusConflict {
		t.Errorf("active back to joined = %d, want 409", got)
	}

	// By hand, where no account says otherwise: each stage, there and back.
	for _, s := range []string{stageNotNow, stageInvited, stageJoined, stageActive, stageNew} {
		if got := w.setStage("sam@example.com", s); got != http.StatusOK {
			t.Fatalf("sam to %s = %d", s, got)
		}
		if got := w.signup("sam@example.com"); got.Stage != s || got.Seen != "" {
			t.Fatalf("sam: %+v, want %s", got, s)
		}
	}
	if got := w.setStage("sam@example.com", "vip"); got != http.StatusBadRequest {
		t.Errorf("a made-up stage = %d", got)
	}
	// A note, kept (with the stage) when they sign up again.
	sam := w.signup("sam@example.com")
	w.setStage("sam@example.com", stageNotNow)
	if rec := w.console("PUT", betaPath(sam.ID, ""), map[string]any{"note": "  Ask again\nin January "}); rec.Code != http.StatusOK {
		t.Fatalf("note = %d %s", rec.Code, rec.Body)
	}
	if rec := w.console("PUT", betaPath(sam.ID, ""), map[string]any{"note": strings.Repeat("x", 281)}); rec.Code != http.StatusBadRequest {
		t.Errorf("a long note = %d", rec.Code)
	}
	if rec := w.beta(map[string]any{"email": "sam@example.com", "name": "Sam Again"}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if sam = w.signup("sam@example.com"); sam.Stage != stageNotNow || sam.Note != "Ask again in January" || sam.Name != "Sam Again" {
		t.Errorf("after signing up again: %+v", sam)
	}

	counts := w.betaList().Counts
	if counts[stageActive] != 1 || counts[stageNotNow] != 1 || counts[stageNew] != 0 {
		t.Errorf("counts %v", counts)
	}
	// The record names the signup by number, never the person.
	if n := w.count(`SELECT COUNT(*) FROM console_actions WHERE action IN ('beta_stage', 'beta_note') AND (detail LIKE '%sam%' OR user_email != '')`); n != 0 {
		t.Errorf("%d records name the person", n)
	}
}

func TestBetaQueue_aNewLinkWithdrawsTheOldOne(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.beta(nil)
	first, _ := w.betaInvite("robin@example.com")
	second, row := w.betaInvite("robin@example.com")
	if first == second || row.Invitation.Status != "waiting" {
		t.Fatalf("second link: %+v", row)
	}
	if w.do("GET", first, nil, nil).Code != http.StatusNotFound {
		t.Error("the first link still works")
	}
	if w.do("GET", second, nil, nil).Code != http.StatusOK {
		t.Error("the new link does not work")
	}
	// A withdrawn one shows on the row, and New link makes another.
	if _, err := w.central.Exec(`UPDATE account_invitations SET revoked_at = 'x' WHERE revoked_at = ''`); err != nil {
		t.Fatal(err)
	}
	if got := w.signup("robin@example.com"); got.Invitation.Status != "withdrawn" || got.Stage != stageInvited {
		t.Errorf("withdrawn: %+v", got)
	}
	if _, row := w.betaInvite("robin@example.com"); row.Invitation.Status != "waiting" {
		t.Errorf("new link: %+v", row)
	}
}

func TestBetaQueue_deleteNeverTouchesAnAccount(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.beta(nil)
	w.beta(map[string]any{"email": "sam@example.com", "name": "Sam Person"})
	path, _ := w.betaInvite("robin@example.com")
	body := url.Values{"password": {"robin-long-password-1"}}.Encode()
	if made := w.do("POST", path, body, asForm("")); made.Code != http.StatusOK {
		t.Fatalf("join = %d", made.Code)
	}
	waiting, _ := w.betaInvite("sam@example.com")

	for _, e := range []string{"robin@example.com", "sam@example.com"} {
		rec := w.console("DELETE", betaPath(w.signup(e).ID, ""), nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("delete %s = %d %s", e, rec.Code, rec.Body)
		}
	}
	if got := w.betaList(); got.Total != 0 {
		t.Fatalf("still listed: %+v", got)
	}
	if w.do("GET", waiting, nil, nil).Code != http.StatusNotFound {
		t.Error("an unused invitation survived the delete")
	}
	if n := w.count(`SELECT COUNT(*) FROM memberships WHERE email = 'robin@example.com'`); n != 1 {
		t.Errorf("robin's account: %d memberships", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM console_actions WHERE action = 'beta_deleted' AND operator = ?`, operatorLogin); n != 2 {
		t.Errorf("%d deletes recorded", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM console_actions WHERE action = 'beta_deleted' AND (detail LIKE '%@%' OR detail LIKE '%Sam%' OR user_email != '')`); n != 0 {
		t.Error("the record of a delete names the person")
	}
	if rec := w.console("DELETE", betaPath(999, ""), nil); rec.Code != http.StatusNotFound {
		t.Errorf("deleting nobody = %d", rec.Code)
	}
}

func TestBetaQueue_aViewerWithoutTheNewPermissions(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.beta(nil)
	id := w.signup("robin@example.com").ID
	invite, edit, del := betaPath(id, "/invite"), betaPath(id, ""), betaPath(id, "")
	try := func(login, method, path string) int {
		return w.as(login, method, path, map[string]any{"stage": stageNotNow}).Code
	}

	viewer := w.addStaff("vic@example.com", 0, permBetaView, permContactsView)
	if got := w.status("vic@example.com", "GET", "/v1/console/beta"); got != http.StatusOK {
		t.Errorf("viewer reads = %d", got)
	}
	for _, c := range [][2]string{{"POST", invite}, {"PUT", edit}, {"DELETE", del}} {
		if got := try("vic@example.com", c[0], c[1]); got != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d, want 403", c[0], c[1], got)
		}
	}
	// Edit without Invitations: create may set a stage, not invite.
	w.editStaff(viewer, 0, ticks(true, permBetaView, permContactsView, permBetaEdit))
	if got := try("vic@example.com", "POST", invite); got != http.StatusForbidden {
		t.Errorf("invite without invitations.create = %d", got)
	}
	if got := try("vic@example.com", "PUT", edit); got != http.StatusOK {
		t.Errorf("edit = %d", got)
	}
	if got := try("vic@example.com", "DELETE", del); got != http.StatusForbidden {
		t.Errorf("delete without beta.delete = %d", got)
	}
	// Without contact details: nothing, not even with every beta box.
	w.addStaff("nina@example.com", 0, permBetaView, permBetaEdit, permBetaDelete, permInvitationsCreate)
	for _, c := range [][2]string{{"POST", invite}, {"PUT", edit}, {"DELETE", del}} {
		if got := try("nina@example.com", c[0], c[1]); got != http.StatusForbidden {
			t.Errorf("no contacts %s = %d, want 403", c[0], got)
		}
	}
	w.editStaff(viewer, 0, ticks(true, permBetaView, permContactsView, permBetaEdit, permInvitationsCreate, permBetaDelete))
	if got := try("vic@example.com", "POST", invite); got != http.StatusOK {
		t.Errorf("invite with every box = %d", got)
	}
	if got := try("vic@example.com", "DELETE", del); got != http.StatusOK {
		t.Errorf("delete with every box = %d", got)
	}
	// None of it from another site's page.
	w.beta(map[string]any{"email": "z@example.com"})
	zid := w.signup("z@example.com").ID
	if rec := knockWith(w.door, "DELETE", betaPath(zid, ""), nil, asLogin(operatorLogin, nil)); rec.Code != http.StatusForbidden {
		t.Errorf("delete without the console's header = %d", rec.Code)
	}
}

func TestBetaQueue_csvHasTheStage(t *testing.T) {
	w, _, _ := consoleWorld(t)
	w.beta(nil)
	w.console("PUT", betaPath(w.signup("robin@example.com").ID, ""), map[string]any{"stage": stageNotNow, "note": "=1+1"})
	rows, err := csv.NewReader(w.console("GET", "/v1/console/beta.csv", nil).Body).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %v (%v)", rows, err)
	}
	if !slices.Equal(rows[0][5:], []string{"stage", "stage_changed_utc", "note"}) ||
		rows[1][5] != stageNotNow || rows[1][6] == "" || rows[1][7] != "'=1+1" {
		t.Errorf("csv %q", rows)
	}
}
