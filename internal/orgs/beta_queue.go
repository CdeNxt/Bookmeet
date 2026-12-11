package orgs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The beta signups as a queue (SPEC-beta-queue.md, release 1.58.3). The operator works
// down the list: invites someone (an ordinary invitation, which they send themself),
// and follows them through to an account and a connected calendar.
//
//   - A stage is set by hand, and BookMeet moves it on by itself when it can see further:
//     an account for that address is Joined, and one with a calendar connected is Active.
//     A hand-set stage cannot go back past what BookMeet sees.
//   - Signing up again keeps the stage and the note (the form's upsert leaves them alone).
//   - Deleting removes the signup and withdraws an unused invitation for that address. It
//     never touches an account. The record says who and when, not who it was.
//
// The columns are only added, with defaults, so 1.58.2 still runs on the same database.

const (
	stageNew     = "new"
	stageInvited = "invited"
	stageJoined  = "joined"
	stageActive  = "active"
	stageNotNow  = "not_now"
)

// betaStages is every stage, in the page's order.
var betaStages = []string{stageNew, stageInvited, stageJoined, stageActive, stageNotNow}

var betaColumns = []string{
	"stage TEXT NOT NULL DEFAULT 'new'",
	"stage_at TEXT NOT NULL DEFAULT ''",        // when the stage last changed; '' while it is still new
	"note TEXT NOT NULL DEFAULT ''",            // the operator's one short note
	"invitation_id INTEGER NOT NULL DEFAULT 0", // the latest invitation made from this row
}

const betaNoteMax = 280

// stageRank is how far along a stage is. Not now is parked: it is no further than New.
func stageRank(s string) int {
	switch s {
	case stageInvited:
		return 1
	case stageJoined:
		return 2
	case stageActive:
		return 3
	}
	return 0
}

func knownStage(s string) bool {
	for _, k := range betaStages {
		if k == s {
			return true
		}
	}
	return false
}

type betaInvitation struct {
	Status    string `json:"status"` // waiting | used | expired | withdrawn
	ExpiresAt string `json:"expires_at"`
}

type betaRow struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Email       string   `json:"email"`
	AI          []string `json:"ai"`
	CurrentTool string   `json:"current_tool"`
	CreatedAt   string   `json:"created_at"`
	Stage       string   `json:"stage"`
	StageAt     string   `json:"stage_at"`
	Note        string   `json:"note"`
	// Seen is what BookMeet itself sees for the address: "", "joined" or "active".
	Seen string `json:"seen"`
	// Connected names the kinds of thing the account has connected, as the customer page does.
	Connected  []string        `json:"connected"`
	Invitation *betaInvitation `json:"invitation,omitempty"`

	invitationID int64
}

type accountSeen struct {
	stage     string
	connected []string
}

// accountsByAddress is what BookMeet can see of every address that signs in somewhere:
// joined, or active once a calendar is connected. Each served account is asked through
// its handler (SupportMembers), and the central index covers one that is not loaded.
func (m *Manager) accountsByAddress(ctx context.Context) (map[string]accountSeen, error) {
	out := map[string]accountSeen{}
	rows, err := m.central.QueryContext(ctx, `SELECT DISTINCT email FROM memberships`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out[strings.ToLower(e)] = accountSeen{stage: stageJoined}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, o := range m.loaded() {
		people, err := o.handler.SupportMembers(ctx)
		if err != nil {
			m.logger.ErrorContext(ctx, "beta: read an account's people", "organisation", o.id, "error", err)
			continue
		}
		for _, p := range people {
			e := strings.ToLower(p.Email)
			s := out[e]
			if s.stage == "" {
				s.stage = stageJoined
			}
			for _, k := range p.Connected {
				if !containsString(s.connected, k) {
					s.connected = append(s.connected, k)
				}
				if strings.Contains(strings.ToLower(k), "calendar") {
					s.stage = stageActive
				}
			}
			out[e] = s
		}
	}
	return out, nil
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// betaRows reads the signups (all, or one by id), oldest first, each with what BookMeet
// sees. A stage BookMeet can see past is moved on and stored, so the counts, the export
// and the date of the change agree with the page.
func (m *Manager) betaRows(ctx context.Context, id int64) ([]betaRow, error) {
	q := `
		SELECT b.id, b.name, b.email, b.ai_app, b.current_tool, b.created_at, b.stage, b.stage_at, b.note, b.invitation_id,
		       COALESCE(i.used_at, ''), COALESCE(i.revoked_at, ''), COALESCE(i.expires_at, '')
		FROM beta_signups b LEFT JOIN account_invitations i ON i.id = b.invitation_id`
	args := []any{}
	if id != 0 {
		q += ` WHERE b.id = ?`
		args = append(args, id)
	}
	rows, err := m.central.QueryContext(ctx, q+` ORDER BY b.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	out := []betaRow{}
	at := time.Now()
	for rows.Next() {
		var b betaRow
		var apps, used, revoked, expires string
		if err := rows.Scan(&b.ID, &b.Name, &b.Email, &apps, &b.CurrentTool, &b.CreatedAt, &b.Stage, &b.StageAt, &b.Note,
			&b.invitationID, &used, &revoked, &expires); err != nil {
			_ = rows.Close()
			return nil, err
		}
		b.AI = appLabels(apps)
		if !knownStage(b.Stage) {
			b.Stage = stageNew
		}
		if b.invitationID != 0 && expires != "" {
			b.Invitation = &betaInvitation{Status: invitationStatus(used, revoked, expires, at), ExpiresAt: expires}
		}
		out = append(out, b)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	seen, err := m.accountsByAddress(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		b := &out[i]
		s := seen[strings.ToLower(b.Email)]
		b.Seen, b.Connected = s.stage, s.connected
		if b.Connected == nil {
			b.Connected = []string{}
		}
		if stageRank(s.stage) > stageRank(b.Stage) {
			stamp := now()
			if _, err := m.central.ExecContext(ctx,
				`UPDATE beta_signups SET stage = ?, stage_at = ? WHERE id = ? AND stage = ?`, s.stage, stamp, b.ID, b.Stage); err != nil {
				m.logger.ErrorContext(ctx, "beta: move a signup on", "error", err)
			}
			b.Stage, b.StageAt = s.stage, stamp
		}
	}
	return out, nil
}

func (m *Manager) betaQueue(ctx context.Context) ([]betaRow, error) { return m.betaRows(ctx, 0) }

// betaOne is one signup by the {id} in the path, or an answer already given.
func (m *Manager) betaOne(w http.ResponseWriter, r *http.Request) (betaRow, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		consoleError(w, http.StatusNotFound, "that signup is not on the list")
		return betaRow{}, false
	}
	list, err := m.betaRows(r.Context(), id)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the signups")
		return betaRow{}, false
	}
	if len(list) != 1 {
		consoleError(w, http.StatusNotFound, "that signup is no longer on the list")
		return betaRow{}, false
	}
	return list[0], true
}

// consoleBeta handles GET /v1/console/beta: every signup, oldest first, with a count for
// each stage.
func (m *Manager) consoleBeta(w http.ResponseWriter, r *http.Request, _ consoleViewer) {
	list, err := m.betaQueue(r.Context())
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the signups")
		return
	}
	counts := map[string]int{}
	for _, s := range betaStages {
		counts[s] = 0
	}
	for _, b := range list {
		counts[b.Stage]++
	}
	consoleJSON(w, http.StatusOK, map[string]any{"signups": list, "total": len(list), "counts": counts, "stages": betaStages})
}

// recordStage writes a stage change to the console's record: the signup's number, never
// the person.
func (m *Manager) recordStage(ctx context.Context, operator string, id int64, before, after string) (int64, error) {
	return m.note(ctx, operator, consoleRecord{action: "beta_stage",
		detail: "beta signup #" + strconv.FormatInt(id, 10), before: before, after: after})
}

// consoleBetaInvite handles POST /v1/console/beta/{id}/invite: an invitation for that
// person, with their name and address, shown once. It marks them Invited. An earlier link
// still waiting is withdrawn, so one person has one live link.
func (m *Manager) consoleBetaInvite(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	ctx := r.Context()
	b, ok := m.betaOne(w, r)
	if !ok {
		return
	}
	if b.Seen != "" {
		consoleError(w, http.StatusConflict, "they already have an account")
		return
	}
	if b.Invitation != nil && b.Invitation.Status == "waiting" {
		rec, err := m.note(ctx, who.login, consoleRecord{action: "invitation_withdrawn",
			detail: "beta signup #" + strconv.FormatInt(b.ID, 10) + ": replaced by a new link", before: "waiting", after: "withdrawn"})
		if err != nil {
			consoleError(w, http.StatusInternalServerError, "could not make the invitation")
			return
		}
		if _, err := m.central.ExecContext(ctx, `
			UPDATE account_invitations SET revoked_at = ? WHERE id = ? AND used_at = '' AND revoked_at = ''`,
			now(), b.invitationID); err != nil {
			m.amend(ctx, rec, "not withdrawn")
			consoleError(w, http.StatusInternalServerError, "could not make the invitation")
			return
		}
	}
	link, invitation, status, problem := m.makeInvitation(ctx, who.login, b.Name, b.Email)
	if problem != "" {
		consoleError(w, status, problem)
		return
	}
	stage, stageAt := b.Stage, b.StageAt
	if stageRank(stage) < stageRank(stageInvited) {
		stage, stageAt = stageInvited, now()
		if _, err := m.recordStage(ctx, who.login, b.ID, b.Stage, stage); err != nil {
			// The invitation is made and its link must still be shown; the stage stays.
			stage, stageAt = b.Stage, b.StageAt
		}
	}
	if _, err := m.central.ExecContext(ctx,
		`UPDATE beta_signups SET invitation_id = ?, stage = ?, stage_at = ? WHERE id = ?`,
		invitation, stage, stageAt, b.ID); err != nil {
		m.logger.ErrorContext(ctx, "beta: mark invited", "error", err)
	}
	after, err := m.betaRows(ctx, b.ID)
	if err != nil || len(after) != 1 {
		after = []betaRow{b}
	}
	consoleJSON(w, http.StatusOK, map[string]any{"link": link, "signup": after[0]})
}

// consoleBetaEdit handles PUT /v1/console/beta/{id}: a stage set by hand, the note, or both.
func (m *Manager) consoleBetaEdit(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	ctx := r.Context()
	var req struct {
		Stage *string `json:"stage"`
		Note  *string `json:"note"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil || json.Unmarshal(body, &req) != nil || (req.Stage == nil && req.Note == nil) {
		consoleError(w, http.StatusBadRequest, "say the stage or the note")
		return
	}
	var note string
	if req.Note != nil {
		note = oneLine(*req.Note)
		if utf8.RuneCountInString(note) > betaNoteMax {
			consoleError(w, http.StatusBadRequest, "keep the note under 280 characters")
			return
		}
	}
	if req.Stage != nil && !knownStage(*req.Stage) {
		consoleError(w, http.StatusBadRequest, "that is not a stage")
		return
	}
	b, ok := m.betaOne(w, r)
	if !ok {
		return
	}
	if req.Stage != nil && *req.Stage != b.Stage {
		to := *req.Stage
		if stageRank(to) < stageRank(b.Seen) {
			word := "an account"
			if b.Seen == stageActive {
				word = "an account with a calendar connected"
			}
			consoleError(w, http.StatusConflict, "they have "+word+", so they can't be moved back to that stage")
			return
		}
		rec, err := m.recordStage(ctx, who.login, b.ID, b.Stage, to)
		if err != nil {
			consoleError(w, http.StatusInternalServerError, "could not change the stage")
			return
		}
		res, err := m.central.ExecContext(ctx,
			`UPDATE beta_signups SET stage = ?, stage_at = ? WHERE id = ? AND stage = ?`, to, now(), b.ID, b.Stage)
		if n, _ := rowsAffected(res, err); n != 1 {
			m.amend(ctx, rec, "not changed")
			consoleError(w, http.StatusConflict, "that signup changed meanwhile; reload and try again")
			return
		}
	}
	if req.Note != nil && note != b.Note {
		rec, err := m.note(ctx, who.login, consoleRecord{action: "beta_note",
			detail: "beta signup #" + strconv.FormatInt(b.ID, 10)})
		if err != nil {
			consoleError(w, http.StatusInternalServerError, "could not save the note")
			return
		}
		if _, err := m.central.ExecContext(ctx, `UPDATE beta_signups SET note = ? WHERE id = ?`, note, b.ID); err != nil {
			m.amend(ctx, rec, "not saved")
			consoleError(w, http.StatusInternalServerError, "could not save the note")
			return
		}
	}
	after, err := m.betaRows(ctx, b.ID)
	if err != nil || len(after) != 1 {
		consoleError(w, http.StatusInternalServerError, "could not read the signup")
		return
	}
	consoleJSON(w, http.StatusOK, map[string]any{"signup": after[0]})
}

// consoleBetaDelete handles DELETE /v1/console/beta/{id}. The signup goes, and so does any
// invitation for that address that has not been used. An account is never touched.
func (m *Manager) consoleBetaDelete(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		consoleError(w, http.StatusNotFound, "that signup is not on the list")
		return
	}
	var email, stage string
	var invitation int64
	err = m.central.QueryRowContext(ctx, `SELECT email, stage, invitation_id FROM beta_signups WHERE id = ?`, id).
		Scan(&email, &stage, &invitation)
	if errors.Is(err, sql.ErrNoRows) {
		consoleError(w, http.StatusNotFound, "that signup is no longer on the list")
		return
	} else if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not delete the signup")
		return
	}
	// Who and when; not the name or the address.
	rec, err := m.note(ctx, who.login, consoleRecord{action: "beta_deleted",
		detail: "beta signup #" + strconv.FormatInt(id, 10), before: stage, after: "deleted"})
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not delete the signup")
		return
	}
	tx, err := m.central.BeginTx(ctx, nil)
	if err != nil {
		m.amend(ctx, rec, "not deleted")
		consoleError(w, http.StatusInternalServerError, "could not delete the signup")
		return
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE account_invitations SET revoked_at = ?
		WHERE used_at = '' AND revoked_at = '' AND (id = ? OR email = ?)`, now(), invitation, email)
	withdrawn, _ := rowsAffected(res, err)
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM beta_signups WHERE id = ?`, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		m.amend(ctx, rec, "not deleted")
		m.logger.ErrorContext(ctx, "beta: delete a signup", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not delete the signup")
		return
	}
	m.logger.InfoContext(ctx, "beta: signup deleted", "operator", who.login, "signup", id, "invitations_withdrawn", withdrawn)
	consoleJSON(w, http.StatusOK, map[string]any{"deleted": true, "invitations_withdrawn": withdrawn})
}
