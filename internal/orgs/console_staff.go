package orgs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/mail"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The console's staff list and groups (owner's spec, Part F2).
//
//   - Staff are named by email address, trimmed and lower case (consoleLogin) when saved,
//     when read and when the door's identity is looked up; an index holds one row per
//     address in that form. The door says who is asking; this list says whether they are
//     let in at all (no row: 404) and what they may do.
//   - A group is a named set of checkboxes. A person may be in one, and may differ from it
//     box by box: only the differences are stored, so a change to a group reaches every
//     member except where the screen marks them as different.
//   - The owner is made once, from BOOKMEET_OPERATOR_EMAIL, holds every permission, and
//     nothing in the console can change or remove them.
//   - Break-glass: if the list cannot be read, or holds no owner, the address in
//     BOOKMEET_OPERATOR_EMAIL (as the door's signed identity names it) still gets in as
//     the owner.
//   - Nobody gives a box they do not hold, and only the owner gives "Staff and groups".
//   - Nobody but the owner acts on a person or group that holds a box they do not.
//   - Every change is written to console_staff_log in the same transaction: a change that
//     cannot be recorded does not happen.
//
// The central database has one connection, so a transaction here is also the lock: what a
// change reads (who is asking, what the target has) cannot move under it.
// docs/agent-notes/operator-console.md.

// Not built: limiting a person to certain customers (F2 §7). The room for it is
// console_staff.id, which is never used again once its person is removed (AUTOINCREMENT):
// a later table of (staff_id, org_id) can be added beside these without changing them, and
// nobody added afterwards inherits another person's limit.
const staffSchema = `
CREATE TABLE IF NOT EXISTS console_groups (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS console_groups_name ON console_groups (lower(name));
CREATE TABLE IF NOT EXISTS console_group_permissions (
    group_id   INTEGER NOT NULL REFERENCES console_groups(id),
    permission TEXT NOT NULL,
    PRIMARY KEY (group_id, permission)
);
CREATE TABLE IF NOT EXISTS console_staff (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    email      TEXT NOT NULL UNIQUE,       -- lower case
    is_owner   INTEGER NOT NULL DEFAULT 0,
    group_id   INTEGER REFERENCES console_groups(id),
    added_by   TEXT NOT NULL,
    added_at   TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS console_staff_one_owner ON console_staff (is_owner) WHERE is_owner = 1;
-- Where a person differs from their group (or, with no group, from nothing).
CREATE TABLE IF NOT EXISTS console_staff_overrides (
    staff_id   INTEGER NOT NULL REFERENCES console_staff(id),
    permission TEXT NOT NULL,
    allowed    INTEGER NOT NULL,           -- 1: ticked for them, 0: unticked for them
    PRIMARY KEY (staff_id, permission)
);
CREATE TABLE IF NOT EXISTS console_staff_log (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    actor        TEXT NOT NULL,            -- who changed it; "server" for the owner's creation
    action       TEXT NOT NULL,            -- owner_created | staff_added | staff_changed | staff_removed | group_created | group_changed | group_deleted
    target       TEXT NOT NULL,            -- the person's address or the group's name
    before_state TEXT NOT NULL DEFAULT '', -- JSON (staffState), empty when there was nothing
    after_state  TEXT NOT NULL DEFAULT '', -- JSON, empty when there is nothing left
    at           TEXT NOT NULL
);
`

// migrateStaffEmails brings the staff list to the form it is looked up by: every address
// trimmed and lower case, one row per address in that form, held by an index. It runs each
// time the central database is opened and changes nothing once done. Two rows that are the
// same address stop the start: which of them is the person is not for the program to guess.
func migrateStaffEmails(ctx context.Context, central *sql.DB) error {
	tx, err := central.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	first := map[string]int64{}
	change := map[int64]string{}
	if err := each(ctx, tx, `SELECT id, email FROM console_staff ORDER BY id`, func(rows *sql.Rows) error {
		var id int64
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			return err
		}
		low := consoleLogin(email)
		if other, taken := first[low]; taken {
			return fmt.Errorf("console_staff rows %d and %d are the same address in different capitals or spacing: remove one by hand, then start again", other, id)
		}
		first[low] = id
		if low != email {
			change[id] = low
		}
		return nil
	}); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(change)) {
		if _, err := tx.ExecContext(ctx, `UPDATE console_staff SET email = ? WHERE id = ?`, change[id], id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`CREATE UNIQUE INDEX IF NOT EXISTS console_staff_email_lower ON console_staff (lower(email))`); err != nil {
		return err
	}
	return tx.Commit()
}

// querier is a database or one of its transactions.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type permSet map[consolePerm]bool

// list is the set in the permission list's order. A stored key that is no longer in the
// list is nothing.
func (s permSet) list() []consolePerm {
	out := []consolePerm{}
	for _, p := range allConsolePerms() {
		if s[p] {
			out = append(out, p)
		}
	}
	return out
}

// effective is what someone holds: their group's boxes, with their own differences.
func effective(group permSet, overrides map[consolePerm]bool) permSet {
	out := permSet{}
	for _, p := range allConsolePerms() {
		allowed, own := overrides[p]
		if own && allowed || !own && group[p] {
			out[p] = true
		}
	}
	return out
}

// differences keeps only the overrides that say something other than the group does.
func differences(group permSet, overrides map[consolePerm]bool) map[consolePerm]bool {
	out := map[consolePerm]bool{}
	for p, allowed := range overrides {
		if allowed != group[p] {
			out[p] = allowed
		}
	}
	return out
}

type staffRow struct {
	ID        int64                `json:"id"`
	Email     string               `json:"email"`
	Owner     bool                 `json:"owner"`
	GroupID   int64                `json:"group_id"` // 0: no group
	Overrides map[consolePerm]bool `json:"overrides"`
	// Permissions is what is in force for them.
	Permissions []consolePerm `json:"permissions"`
}

type groupRow struct {
	ID          int64         `json:"id"`
	Name        string        `json:"name"`
	Permissions []consolePerm `json:"permissions"`
	Members     int           `json:"members"`
}

func (g groupRow) set() permSet {
	out := permSet{}
	for _, p := range g.Permissions {
		out[p] = true
	}
	return out
}

// readStaff reads the whole staff list and every group. It is small: people who work here.
func readStaff(ctx context.Context, q querier) (staff []staffRow, groups []groupRow, err error) {
	groups, staff = []groupRow{}, []staffRow{}
	sets := map[int64]permSet{}
	if err := each(ctx, q, `SELECT group_id, permission FROM console_group_permissions`, func(rows *sql.Rows) error {
		var id int64
		var p consolePerm
		if err := rows.Scan(&id, &p); err != nil {
			return err
		}
		if sets[id] == nil {
			sets[id] = permSet{}
		}
		sets[id][p] = true
		return nil
	}); err != nil {
		return nil, nil, err
	}
	if err := each(ctx, q, `SELECT id, name FROM console_groups ORDER BY lower(name)`, func(rows *sql.Rows) error {
		var g groupRow
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			return err
		}
		g.Permissions = sets[g.ID].list()
		groups = append(groups, g)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	overrides := map[int64]map[consolePerm]bool{}
	if err := each(ctx, q, `SELECT staff_id, permission, allowed FROM console_staff_overrides`, func(rows *sql.Rows) error {
		var id int64
		var p consolePerm
		var allowed bool
		if err := rows.Scan(&id, &p, &allowed); err != nil {
			return err
		}
		if !knownConsolePerm(p) {
			return nil
		}
		if overrides[id] == nil {
			overrides[id] = map[consolePerm]bool{}
		}
		overrides[id][p] = allowed
		return nil
	}); err != nil {
		return nil, nil, err
	}
	if err := each(ctx, q, `SELECT id, email, is_owner, COALESCE(group_id, 0) FROM console_staff ORDER BY is_owner DESC, email`, func(rows *sql.Rows) error {
		s := staffRow{Overrides: map[consolePerm]bool{}}
		if err := rows.Scan(&s.ID, &s.Email, &s.Owner, &s.GroupID); err != nil {
			return err
		}
		s.Email = consoleLogin(s.Email)
		if s.Owner {
			// The owner holds everything, whatever any other row says.
			s.GroupID, s.Permissions = 0, allConsolePerms()
		} else {
			if o := overrides[s.ID]; o != nil {
				s.Overrides = o
			}
			s.Permissions = effective(sets[s.GroupID], s.Overrides).list()
		}
		staff = append(staff, s)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	for i := range groups {
		for _, s := range staff {
			if s.GroupID == groups[i].ID {
				groups[i].Members++
			}
		}
	}
	return staff, groups, nil
}

func each(ctx context.Context, q querier, query string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func viewerOf(s staffRow) consoleViewer {
	v := consoleViewer{login: s.Email, owner: s.Owner, holds: map[consolePerm]bool{}}
	for _, p := range s.Permissions {
		v.holds[p] = true
	}
	return v
}

// viewer reads one login's place on the staff list, now. ok is false for anyone not on it.
// The one exception is break-glass: with a list that cannot be read, or that has lost its
// owner, the address in BOOKMEET_OPERATOR_EMAIL is the owner.
func (m *Manager) viewer(ctx context.Context, login string) (v consoleViewer, ok bool, err error) {
	login = consoleLogin(login)
	if login == "" {
		return v, false, nil
	}
	breakGlass := login == operatorFromEnv()
	staff, err := m.staffNow(ctx)
	if err != nil {
		if breakGlass {
			m.logger.WarnContext(ctx, "console: the staff list cannot be read; the owner in BOOKMEET_OPERATOR_EMAIL is let in", "error", err)
			return consoleViewer{login: login, owner: true}, true, nil
		}
		return v, false, err
	}
	if breakGlass && !slices.ContainsFunc(staff, func(s staffRow) bool { return s.Owner }) {
		m.logger.WarnContext(ctx, "console: the staff list has no owner; the owner in BOOKMEET_OPERATOR_EMAIL is let in and recorded again")
		m.ensureOwner(ctx)
		return consoleViewer{login: login, owner: true}, true, nil
	}
	for _, s := range staff {
		if s.Email == login {
			return viewerOf(s), true, nil
		}
	}
	return v, false, nil
}

// staffNow is the staff list as it stands, read in one go.
func (m *Manager) staffNow(ctx context.Context) ([]staffRow, error) {
	tx, err := m.central.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	staff, _, err := readStaff(ctx, tx)
	return staff, err
}

// ── the owner ───────────────────────────────────────────────────────────────

// ensureOwner makes the owner from BOOKMEET_OPERATOR_EMAIL, once: when there is none on
// record. A later change of the setting changes nothing here, so that editing a setting
// cannot hand the console to someone else; the log says when the two differ (never the
// addresses).
func (m *Manager) ensureOwner(ctx context.Context) {
	email := consoleLogin(os.Getenv("BOOKMEET_OPERATOR_EMAIL"))
	err := func() error {
		tx, err := m.central.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		var owner string
		switch err := tx.QueryRowContext(ctx, `SELECT email FROM console_staff WHERE is_owner = 1`).Scan(&owner); {
		case err == nil:
			if email != "" && email != owner {
				m.logger.WarnContext(ctx, "console: BOOKMEET_OPERATOR_EMAIL is not the owner on record; the record stands")
			}
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if email == "" {
			return nil
		}
		at := now()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO console_staff (email, is_owner, added_by, added_at, updated_at) VALUES (?, 1, 'server', ?, ?)
			ON CONFLICT (email) DO UPDATE SET is_owner = 1, group_id = NULL, updated_at = excluded.updated_at`,
			email, at, at); err != nil {
			return err
		}
		if err := logStaff(ctx, tx, "server", "owner_created", email, nil,
			&staffState{Owner: true, Permissions: allConsolePerms()}); err != nil {
			return err
		}
		m.logger.InfoContext(ctx, "console: the owner was recorded from BOOKMEET_OPERATOR_EMAIL")
		return tx.Commit()
	}()
	if err != nil {
		m.logger.ErrorContext(ctx, "console: record the owner", "error", err)
	}
}

// ownerSettingDiffers reports whether BOOKMEET_OPERATOR_EMAIL names someone other than the
// owner on record. The record stands; the owner is told, in the console and the log.
func (m *Manager) ownerSettingDiffers(ctx context.Context) bool {
	set := operatorFromEnv()
	var owner string
	return set != "" &&
		m.central.QueryRowContext(ctx, `SELECT email FROM console_staff WHERE is_owner = 1`).Scan(&owner) == nil &&
		consoleLogin(owner) != set
}

// someoneMayEnter reports whether the console has anyone to open for: an owner on record,
// or one named in the setting (who gets in even if the list is broken).
func (m *Manager) someoneMayEnter(ctx context.Context) bool {
	m.ensureOwner(ctx)
	var one int
	return operatorFromEnv() != "" ||
		m.central.QueryRowContext(ctx, `SELECT 1 FROM console_staff WHERE is_owner = 1`).Scan(&one) == nil
}

// ── the record of changes ───────────────────────────────────────────────────

// staffState is a person or a group as the record keeps it, before or after a change.
type staffState struct {
	Name        string               `json:"name,omitempty"`  // a group's name
	Owner       bool                 `json:"owner,omitempty"` // the owner
	Group       string               `json:"group,omitempty"` // a person's group
	Permissions []consolePerm        `json:"permissions"`     // what is in force
	Differs     map[consolePerm]bool `json:"differs,omitempty"`
	Members     []string             `json:"members,omitempty"` // who a group's change reached
}

func logStaff(ctx context.Context, q querier, actor, action, target string, before, after *staffState) error {
	text := func(s *staffState) (string, error) {
		if s == nil {
			return "", nil
		}
		b, err := json.Marshal(s)
		return string(b), err
	}
	b, err := text(before)
	if err != nil {
		return err
	}
	a, err := text(after)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO console_staff_log (actor, action, target, before_state, after_state, at) VALUES (?, ?, ?, ?, ?, ?)`,
		actor, action, target, b, a, now())
	return err
}

type staffLogEntry struct {
	Actor  string          `json:"actor"`
	Action string          `json:"action"`
	Target string          `json:"target"`
	Before json.RawMessage `json:"before"`
	After  json.RawMessage `json:"after"`
	At     string          `json:"at"`
}

func staffLog(ctx context.Context, q querier) ([]staffLogEntry, error) {
	out := []staffLogEntry{}
	err := each(ctx, q, `
		SELECT actor, action, target, before_state, after_state, at FROM console_staff_log ORDER BY id DESC LIMIT 200`,
		func(rows *sql.Rows) error {
			var e staffLogEntry
			var before, after string
			if err := rows.Scan(&e.Actor, &e.Action, &e.Target, &before, &after, &e.At); err != nil {
				return err
			}
			if before != "" {
				e.Before = json.RawMessage(before)
			}
			if after != "" {
				e.After = json.RawMessage(after)
			}
			out = append(out, e)
			return nil
		})
	return out, err
}

// ── the Staff screen ────────────────────────────────────────────────────────

type consoleStaffPage struct {
	Areas  []consoleArea   `json:"areas"`
	Staff  []staffRow      `json:"staff"`
	Groups []groupRow      `json:"groups"`
	Log    []staffLogEntry `json:"log"`
	You    consoleYou      `json:"you"`
}

type consoleYou struct {
	Login       string        `json:"login"`
	Owner       bool          `json:"owner"`
	Permissions []consolePerm `json:"permissions"`
	Grantable   []consolePerm `json:"grantable"`
}

func you(v consoleViewer) consoleYou {
	return consoleYou{Login: v.login, Owner: v.owner, Permissions: v.permissions(), Grantable: v.grantable()}
}

// consoleStaffList handles GET /v1/console/staff: the permission list, the people, the
// groups and the record of changes.
func (m *Manager) consoleStaffList(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	page := consoleStaffPage{Areas: consoleAreas, You: you(who)}
	err := func() error {
		tx, err := m.central.BeginTx(r.Context(), nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if page.Staff, page.Groups, err = readStaff(r.Context(), tx); err != nil {
			return err
		}
		page.Log, err = staffLog(r.Context(), tx)
		return err
	}()
	if err != nil {
		m.logger.ErrorContext(r.Context(), "console: staff", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not read the staff list")
		return
	}
	consoleJSON(w, http.StatusOK, page)
}

// staffRefusal is a change that is not made, and what the person is told.
type staffRefusal struct {
	status int
	msg    string
	people []string // who stands in the way, when that is the reason
}

func (e staffRefusal) Error() string { return e.msg }

func refuse(status int, msg string) error { return staffRefusal{status: status, msg: msg} }

// staffTx is what a change works with: who is asking, as they are inside the change, and
// the list as it stands.
type staffTx struct {
	ctx    context.Context
	tx     *sql.Tx
	actor  consoleViewer
	staff  []staffRow
	groups []groupRow
}

func (s *staffTx) person(id int64) (staffRow, error) {
	for _, p := range s.staff {
		if p.ID == id {
			if p.Owner {
				return p, refuse(http.StatusForbidden, "The owner cannot be changed or removed here.")
			}
			return p, nil
		}
	}
	return staffRow{}, refuse(http.StatusNotFound, "That person is not on the staff list.")
}

func (s *staffTx) group(id int64) (groupRow, error) {
	if id == 0 {
		return groupRow{}, nil
	}
	for _, g := range s.groups {
		if g.ID == id {
			return g, nil
		}
	}
	return groupRow{}, refuse(http.StatusNotFound, "That group does not exist.")
}

func (s *staffTx) members(group int64) []string {
	var out []string
	for _, p := range s.staff {
		if p.GroupID == group && !p.Owner {
			out = append(out, p.Email)
		}
	}
	return out
}

// notAbove refuses a change to someone, or to a group, that holds a box the actor does not
// hold. The owner holds every box, so nothing is above them.
func (s *staffTx) notAbove(holds []consolePerm, refusal string) error {
	for _, p := range holds {
		if !s.actor.can(p) {
			return refuse(http.StatusForbidden, refusal+": "+permWords(p)+".")
		}
	}
	return nil
}

const (
	abovePerson = "You can't change or remove someone who has a permission you don't have"
	aboveGroup  = "You can't change or delete a group that has a permission you don't have"
	aboveMember = "You can't change this group: it would change someone who has a permission you don't have"
)

// mayAdd checks that every box in after that was not in before is one the actor may give.
func (s *staffTx) mayAdd(before, after permSet) error {
	for _, p := range after.list() {
		if before[p] || s.actor.mayGrant(p) {
			continue
		}
		if ownerOnlyGrant(p) {
			return refuse(http.StatusForbidden, "Only the owner can give Staff and groups.")
		}
		return refuse(http.StatusForbidden, "You can't give a permission you don't have: "+permWords(p)+".")
	}
	return nil
}

func permWords(p consolePerm) string {
	area, action, _ := strings.Cut(string(p), ".")
	for _, a := range consoleAreas {
		if a.Key == area {
			return a.Label + ": " + action
		}
	}
	return string(p)
}

// changeStaff runs one change to the staff list or the groups. need is read again inside
// the transaction, so a permission taken away a moment ago does not carry a change through.
// Afterwards, anyone who no longer may "Sign in as" has their open sessions ended, and
// the answer is the Staff screen as it now is.
func (m *Manager) changeStaff(w http.ResponseWriter, r *http.Request, who consoleViewer, need consolePerm, change func(*staffTx) error) {
	// A browser that goes away half way must not stop what follows the commit.
	ctx := context.WithoutCancel(r.Context())
	err := func() error {
		tx, err := m.central.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		s := &staffTx{ctx: ctx, tx: tx}
		if s.staff, s.groups, err = readStaff(ctx, tx); err != nil {
			return err
		}
		i := slices.IndexFunc(s.staff, func(p staffRow) bool { return p.Email == who.login })
		if i < 0 {
			return refuse(http.StatusNotFound, "not found")
		}
		if s.actor = viewerOf(s.staff[i]); !s.actor.can(need) {
			return refuse(http.StatusForbidden, "Not allowed")
		}
		if err := change(s); err != nil {
			return err
		}
		return tx.Commit()
	}()
	var no staffRefusal
	switch {
	case errors.As(err, &no):
		if no.people != nil {
			consoleJSON(w, no.status, map[string]any{"error": no.msg, "members": no.people})
			return
		}
		consoleError(w, no.status, no.msg)
		return
	case err != nil:
		m.logger.ErrorContext(ctx, "console: change staff", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not make that change")
		return
	}
	m.logger.InfoContext(ctx, "console: staff or groups changed", "operator", who.login, "method", r.Method, "path", r.URL.Path)
	m.endSupportNoLongerAllowed(ctx)
	after, ok, err := m.viewer(ctx, who.login)
	if err != nil || !ok || !after.can(permStaffView) {
		// They changed their own access: there is no screen to answer with.
		consoleJSON(w, http.StatusOK, map[string]any{"done": true})
		return
	}
	m.consoleStaffList(w, r.WithContext(ctx), after)
}

// endSupportNoLongerAllowed ends every open "Sign in as" session whose starter is no longer
// on the staff list with that permission. Without this a person removed from the console
// would keep a customer's account open for the rest of the hour.
func (m *Manager) endSupportNoLongerAllowed(ctx context.Context) {
	type open struct {
		operator, hash string
		org            int64
	}
	var all []open
	if err := each(ctx, m.central, `
		SELECT operator, org_id, session_hash FROM support_log WHERE ended_at = '' AND expires_at > ?`,
		func(rows *sql.Rows) error {
			var o open
			if err := rows.Scan(&o.operator, &o.org, &o.hash); err != nil {
				return err
			}
			all = append(all, o)
			return nil
		}, time.Now().UTC().Format(time.RFC3339)); err != nil {
		m.logger.ErrorContext(ctx, "console: open support sessions", "error", err)
		return
	}
	for _, o := range all {
		who, ok, err := m.viewer(ctx, o.operator)
		if err == nil && ok && who.can(permSignInAsUse) {
			continue
		}
		if _, err := m.central.ExecContext(ctx, `DELETE FROM support_handoffs WHERE session_hash = ?`, o.hash); err != nil {
			m.logger.ErrorContext(ctx, "console: drop a hand-off", "error", err)
		}
		if m.get(o.org) != nil {
			m.endUnopened(ctx, o.org, o.hash)
		}
	}
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil || json.Unmarshal(body, v) != nil {
		consoleError(w, http.StatusBadRequest, "that request could not be read")
		return false
	}
	return true
}

func pathID(r *http.Request) int64 {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return -1
	}
	return id
}

// personRequest is a person's access as the Staff screen sends it: a group (0 for none)
// and the boxes ticked or unticked for them alone.
type personRequest struct {
	Email     string               `json:"email"`
	GroupID   *int64               `json:"group_id"`
	Overrides map[consolePerm]bool `json:"overrides"`
}

func (p personRequest) check(w http.ResponseWriter) bool {
	if p.GroupID == nil || p.Overrides == nil {
		consoleError(w, http.StatusBadRequest, "group_id and overrides are required")
		return false
	}
	for perm := range p.Overrides {
		if !knownConsolePerm(perm) {
			consoleError(w, http.StatusBadRequest, "there is no such permission")
			return false
		}
	}
	return true
}

func (s *staffTx) savePerson(id, group int64, overrides map[consolePerm]bool) error {
	var g any
	if group != 0 {
		g = group
	}
	if _, err := s.tx.ExecContext(s.ctx, `UPDATE console_staff SET group_id = ?, updated_at = ? WHERE id = ? AND is_owner = 0`,
		g, now(), id); err != nil {
		return err
	}
	if _, err := s.tx.ExecContext(s.ctx, `DELETE FROM console_staff_overrides WHERE staff_id = ?`, id); err != nil {
		return err
	}
	for _, p := range slices.Sorted(maps.Keys(overrides)) {
		if _, err := s.tx.ExecContext(s.ctx,
			`INSERT INTO console_staff_overrides (staff_id, permission, allowed) VALUES (?, ?, ?)`, id, p, overrides[p]); err != nil {
			return err
		}
	}
	return nil
}

func personState(g groupRow, overrides map[consolePerm]bool) *staffState {
	return &staffState{Group: g.Name, Permissions: effective(g.set(), overrides).list(), Differs: overrides}
}

// consoleAddStaff handles POST /v1/console/staff.
func (m *Manager) consoleAddStaff(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	var req personRequest
	if !readBody(w, r, &req) || !req.check(w) {
		return
	}
	email := consoleLogin(req.Email)
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > 254 {
		consoleError(w, http.StatusBadRequest, "That is not an email address.")
		return
	}
	m.changeStaff(w, r, who, permStaffAdd, func(s *staffTx) error {
		if slices.ContainsFunc(s.staff, func(p staffRow) bool { return p.Email == email }) {
			return refuse(http.StatusConflict, "That address is already on the staff list.")
		}
		g, err := s.group(*req.GroupID)
		if err != nil {
			return err
		}
		own := differences(g.set(), req.Overrides)
		if err := s.mayAdd(permSet{}, effective(g.set(), own)); err != nil {
			return err
		}
		at := now()
		res, err := s.tx.ExecContext(s.ctx, `
			INSERT INTO console_staff (email, added_by, added_at, updated_at) VALUES (?, ?, ?, ?)`,
			email, s.actor.login, at, at)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := s.savePerson(id, g.ID, own); err != nil {
			return err
		}
		return logStaff(s.ctx, s.tx, s.actor.login, "staff_added", email, nil, personState(g, own))
	})
}

// consoleEditStaff handles PUT /v1/console/staff/{id}.
func (m *Manager) consoleEditStaff(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	var req personRequest
	if !readBody(w, r, &req) || !req.check(w) {
		return
	}
	m.changeStaff(w, r, who, permStaffEdit, func(s *staffTx) error {
		p, err := s.person(pathID(r))
		if err != nil {
			return err
		}
		if err := s.notAbove(p.Permissions, abovePerson); err != nil {
			return err
		}
		was, err := s.group(p.GroupID)
		if err != nil {
			return err
		}
		g, err := s.group(*req.GroupID)
		if err != nil {
			return err
		}
		own := differences(g.set(), req.Overrides)
		before, after := effective(was.set(), p.Overrides), effective(g.set(), own)
		if err := s.mayAdd(before, after); err != nil {
			return err
		}
		if g.ID == p.GroupID && maps.Equal(own, p.Overrides) {
			return nil // nothing changed, nothing to record
		}
		if err := s.savePerson(p.ID, g.ID, own); err != nil {
			return err
		}
		return logStaff(s.ctx, s.tx, s.actor.login, "staff_changed", p.Email, personState(was, p.Overrides), personState(g, own))
	})
}

// consoleRemoveStaff handles DELETE /v1/console/staff/{id}. Their next request is a 404.
func (m *Manager) consoleRemoveStaff(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	m.changeStaff(w, r, who, permStaffRemove, func(s *staffTx) error {
		p, err := s.person(pathID(r))
		if err != nil {
			return err
		}
		if err := s.notAbove(p.Permissions, abovePerson); err != nil {
			return err
		}
		g, err := s.group(p.GroupID)
		if err != nil {
			return err
		}
		if _, err := s.tx.ExecContext(s.ctx, `DELETE FROM console_staff_overrides WHERE staff_id = ?`, p.ID); err != nil {
			return err
		}
		if _, err := s.tx.ExecContext(s.ctx, `DELETE FROM console_staff WHERE id = ? AND is_owner = 0`, p.ID); err != nil {
			return err
		}
		return logStaff(s.ctx, s.tx, s.actor.login, "staff_removed", p.Email, personState(g, p.Overrides), nil)
	})
}

// ── groups ──────────────────────────────────────────────────────────────────

type groupRequest struct {
	Name        string        `json:"name"`
	Permissions []consolePerm `json:"permissions"`
}

func (g *groupRequest) check(w http.ResponseWriter) bool {
	g.Name = strings.Join(strings.Fields(g.Name), " ")
	if g.Name == "" || len(g.Name) > 60 {
		consoleError(w, http.StatusBadRequest, "Give the group a name of up to 60 characters.")
		return false
	}
	if g.Permissions == nil {
		consoleError(w, http.StatusBadRequest, "permissions are required")
		return false
	}
	for _, p := range g.Permissions {
		if !knownConsolePerm(p) {
			consoleError(w, http.StatusBadRequest, "there is no such permission")
			return false
		}
	}
	return true
}

func (g groupRequest) set() permSet {
	out := permSet{}
	for _, p := range g.Permissions {
		out[p] = true
	}
	return out
}

func (s *staffTx) nameTaken(name string, except int64) error {
	for _, g := range s.groups {
		if g.ID != except && strings.EqualFold(g.Name, name) {
			return refuse(http.StatusConflict, "There is already a group with that name.")
		}
	}
	return nil
}

func (s *staffTx) saveGroupPermissions(id int64, set permSet) error {
	if _, err := s.tx.ExecContext(s.ctx, `DELETE FROM console_group_permissions WHERE group_id = ?`, id); err != nil {
		return err
	}
	for _, p := range set.list() {
		if _, err := s.tx.ExecContext(s.ctx,
			`INSERT INTO console_group_permissions (group_id, permission) VALUES (?, ?)`, id, p); err != nil {
			return err
		}
	}
	return nil
}

// consoleAddGroup handles POST /v1/console/groups.
func (m *Manager) consoleAddGroup(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	var req groupRequest
	if !readBody(w, r, &req) || !req.check(w) {
		return
	}
	m.changeStaff(w, r, who, permStaffEdit, func(s *staffTx) error {
		if err := s.nameTaken(req.Name, 0); err != nil {
			return err
		}
		if err := s.mayAdd(permSet{}, req.set()); err != nil {
			return err
		}
		at := now()
		res, err := s.tx.ExecContext(s.ctx,
			`INSERT INTO console_groups (name, created_at, updated_at) VALUES (?, ?, ?)`, req.Name, at, at)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := s.saveGroupPermissions(id, req.set()); err != nil {
			return err
		}
		return logStaff(s.ctx, s.tx, s.actor.login, "group_created", req.Name, nil,
			&staffState{Name: req.Name, Permissions: req.set().list()})
	})
}

// consoleEditGroup handles PUT /v1/console/groups/{id}: its name and its boxes. Every
// member has the new boxes on their next request, except where they differ from the group.
func (m *Manager) consoleEditGroup(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	var req groupRequest
	if !readBody(w, r, &req) || !req.check(w) {
		return
	}
	m.changeStaff(w, r, who, permStaffEdit, func(s *staffTx) error {
		g, err := s.group(pathID(r))
		if err != nil {
			return err
		}
		if err := s.notAbove(g.Permissions, aboveGroup); err != nil {
			return err
		}
		if err := s.nameTaken(req.Name, g.ID); err != nil {
			return err
		}
		set := req.set()
		if err := s.mayAdd(g.set(), set); err != nil {
			return err
		}
		// A group's change reaches its members: one who holds more than the actor must not
		// be changed that way either.
		for _, p := range s.staff {
			if p.GroupID == g.ID && !p.Owner && !slices.Equal(effective(set, p.Overrides).list(), p.Permissions) {
				if err := s.notAbove(p.Permissions, aboveMember); err != nil {
					return err
				}
			}
		}
		if req.Name == g.Name && maps.Equal(set, g.set()) {
			return nil
		}
		if _, err := s.tx.ExecContext(s.ctx, `UPDATE console_groups SET name = ?, updated_at = ? WHERE id = ?`,
			req.Name, now(), g.ID); err != nil {
			return err
		}
		if err := s.saveGroupPermissions(g.ID, set); err != nil {
			return err
		}
		// A person's own tick or untick that the group now says too is no longer a
		// difference: what is stored is exactly what the screen marks.
		for _, p := range s.staff {
			if p.GroupID == g.ID && !p.Owner {
				if err := s.savePerson(p.ID, g.ID, differences(set, p.Overrides)); err != nil {
					return err
				}
			}
		}
		members := s.members(g.ID)
		return logStaff(s.ctx, s.tx, s.actor.login, "group_changed", req.Name,
			&staffState{Name: g.Name, Permissions: g.set().list(), Members: members},
			&staffState{Name: req.Name, Permissions: set.list(), Members: members})
	})
}

// consoleDeleteGroup handles DELETE /v1/console/groups/{id}. A group that still has
// members cannot be deleted (J, 2026-12-08): they are moved first, so nobody's access
// changes as a side effect of tidying up.
func (m *Manager) consoleDeleteGroup(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	m.changeStaff(w, r, who, permStaffEdit, func(s *staffTx) error {
		g, err := s.group(pathID(r))
		if err != nil {
			return err
		}
		if g.ID == 0 {
			return refuse(http.StatusNotFound, "That group does not exist.")
		}
		if err := s.notAbove(g.Permissions, aboveGroup); err != nil {
			return err
		}
		if members := s.members(g.ID); len(members) > 0 {
			return staffRefusal{status: http.StatusConflict, msg: "Move these people to another group first", people: members}
		}
		// The owner is never in a group; a row that says so anyway is cleared, not counted.
		if _, err := s.tx.ExecContext(s.ctx, `UPDATE console_staff SET group_id = NULL WHERE group_id = ?`, g.ID); err != nil {
			return err
		}
		if _, err := s.tx.ExecContext(s.ctx, `DELETE FROM console_group_permissions WHERE group_id = ?`, g.ID); err != nil {
			return err
		}
		if _, err := s.tx.ExecContext(s.ctx, `DELETE FROM console_groups WHERE id = ?`, g.ID); err != nil {
			return err
		}
		return logStaff(s.ctx, s.tx, s.actor.login, "group_deleted", g.Name,
			&staffState{Name: g.Name, Permissions: g.set().list()}, nil)
	})
}
