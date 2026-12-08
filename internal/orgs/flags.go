package orgs

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/calnode/calnode/internal/featureflag"
)

// Account flags: which major features each organisation has. They live in the central
// database and only the operator's console changes them. An organisation's own owner
// cannot, by page, API or AI app. One person's own switch, set from the console's customer
// page, comes before the account's (handler.featureOn); it is kept in that organisation's
// own database, where organisation 1 keeps its per-person switches too.
//
// What is in force for one organisation and one flag: its own row, else the "all accounts"
// row (org_id 0), else the flag's default in code. So a new organisation starts with
// exactly the defaults, and a change for all accounts reaches every one of them, including
// those created later. If the table cannot be read, a flag is off.
const flagsSchema = `
CREATE TABLE IF NOT EXISTS account_flags (
    org_id     INTEGER NOT NULL,            -- 0: all accounts with no row of their own
    flag       TEXT NOT NULL,
    state      TEXT NOT NULL CHECK (state IN ('on', 'off')),
    set_by     TEXT NOT NULL DEFAULT '',    -- the operator who changed it
    updated_at TEXT NOT NULL,
    PRIMARY KEY (org_id, flag)
);
`

// allAccounts is the org_id of the row that stands for every account without its own.
const allAccounts int64 = 0

// flagsFresh bounds how long a change made by another process takes to show.
const flagsFresh = 15 * time.Second

type accountFlags struct {
	mu       sync.RWMutex
	ok       bool
	loadedAt time.Time
	rows     map[int64]map[featureflag.Key]bool
}

// flagOn reports whether a flag is on for an organisation. Off when it cannot be read.
func (m *Manager) flagOn(ctx context.Context, org int64, k featureflag.Key) bool {
	def, known := featureflag.Lookup(k)
	if !known {
		return false
	}
	rows, ok := m.flagRows(ctx)
	if !ok {
		return false
	}
	if on, set := rows[org][k]; set {
		return on
	}
	if on, set := rows[allAccounts][k]; set {
		return on
	}
	return def.Default
}

func (m *Manager) flagRows(ctx context.Context) (map[int64]map[featureflag.Key]bool, bool) {
	f := &m.flags
	f.mu.RLock()
	if f.ok && time.Since(f.loadedAt) < flagsFresh {
		defer f.mu.RUnlock()
		return f.rows, true
	}
	f.mu.RUnlock()

	rows, err := m.central.QueryContext(ctx, `SELECT org_id, flag, state FROM account_flags`)
	if err != nil {
		m.logger.WarnContext(ctx, "account flags: load failed, flags read as off", "error", err)
		return nil, false
	}
	defer rows.Close()
	out := map[int64]map[featureflag.Key]bool{}
	for rows.Next() {
		var org int64
		var flag, state string
		if err := rows.Scan(&org, &flag, &state); err != nil {
			m.logger.WarnContext(ctx, "account flags: load failed, flags read as off", "error", err)
			return nil, false
		}
		if out[org] == nil {
			out[org] = map[featureflag.Key]bool{}
		}
		out[org][featureflag.Key(flag)] = state == "on"
	}
	if err := rows.Err(); err != nil {
		m.logger.WarnContext(ctx, "account flags: load failed, flags read as off", "error", err)
		return nil, false
	}
	f.mu.Lock()
	f.rows, f.ok, f.loadedAt = out, true, time.Now()
	f.mu.Unlock()
	return out, true
}

// setFlag changes a flag for one organisation, or for all accounts (org 0): that sets the
// row every account follows and removes each account's own row, so it reaches them all.
func (m *Manager) setFlag(ctx context.Context, org int64, k featureflag.Key, on bool, by string) error {
	state := "off"
	if on {
		state = "on"
	}
	tx, err := m.central.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if org == allAccounts {
		if _, err := tx.ExecContext(ctx, `DELETE FROM account_flags WHERE flag = ? AND org_id != 0`, string(k)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO account_flags (org_id, flag, state, set_by, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (org_id, flag) DO UPDATE SET state = excluded.state, set_by = excluded.set_by, updated_at = excluded.updated_at`,
		org, string(k), state, by, now()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	m.flags.mu.Lock()
	m.flags.ok = false
	m.flags.mu.Unlock()
	return nil
}

// ── the console: GET and PUT /v1/console/flags ──────────────────────────────

type consoleFlagAccount struct {
	ID   int64                    `json:"id"`
	Name string                   `json:"name"`
	On   map[featureflag.Key]bool `json:"on"`  // what is in force
	Own  map[featureflag.Key]bool `json:"own"` // true where the account has its own setting
}

// flagAccount is what one account has: each flag in force, and whether by its own setting.
func (m *Manager) flagAccount(ctx context.Context, rows map[int64]map[featureflag.Key]bool, id int64, name string) consoleFlagAccount {
	a := consoleFlagAccount{ID: id, Name: name, On: map[featureflag.Key]bool{}, Own: map[featureflag.Key]bool{}}
	for _, d := range featureflag.All() {
		a.On[d.Key] = m.flagOn(ctx, id, d.Key)
		_, a.Own[d.Key] = rows[id][d.Key]
	}
	return a
}

// flagWas is a flag as it stands before a change, for the record: on or off, and for all
// accounts also which accounts have a setting of their own, since the change replaces them.
func (m *Manager) flagWas(ctx context.Context, org int64, k featureflag.Key) (string, bool) {
	rows, ok := m.flagRows(ctx)
	if !ok {
		return "", false
	}
	word := func(on bool) string {
		if on {
			return "on"
		}
		return "off"
	}
	was := word(m.flagOn(ctx, org, k))
	if org != allAccounts {
		return was, true
	}
	var own []string
	for _, id := range slices.Sorted(maps.Keys(rows)) {
		if on, set := rows[id][k]; set && id != allAccounts {
			own = append(own, "account "+strconv.FormatInt(id, 10)+" "+word(on))
		}
	}
	if len(own) > 0 {
		was += "; their own: " + strings.Join(own, ", ")
	}
	return was, true
}

// consoleFlags handles GET /v1/console/flags. The accounts are named only to someone who
// may see customers; the switches for all accounts need no more than seeing features.
func (m *Manager) consoleFlags(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	ctx := r.Context()
	rows, ok := m.flagRows(ctx)
	if !ok {
		consoleError(w, http.StatusInternalServerError, "could not read the flags")
		return
	}
	orgRows, err := m.central.QueryContext(ctx, `SELECT id, name FROM organisations WHERE id != ? ORDER BY id`, DefaultOrg)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not list organisations")
		return
	}
	defer orgRows.Close()
	defs := featureflag.All()
	accounts := []consoleFlagAccount{}
	for orgRows.Next() {
		var id int64
		var name string
		if err := orgRows.Scan(&id, &name); err != nil {
			consoleError(w, http.StatusInternalServerError, "could not list organisations")
			return
		}
		if who.can(permCustomersView) {
			accounts = append(accounts, m.flagAccount(ctx, rows, id, who.text(name)))
		}
	}
	everyone := map[featureflag.Key]bool{}
	for _, d := range defs {
		everyone[d.Key] = m.flagOn(ctx, allAccounts, d.Key)
	}
	consoleJSON(w, http.StatusOK, map[string]any{"flags": defs, "all_accounts": everyone, "accounts": accounts})
}

// consoleSetFlag handles PUT /v1/console/flags. Body: {"flag": key, "on": bool,
// "organisation": id}; organisation 0 (or left out) means all accounts. Organisation 1 is
// not set here: its flags are per person, on its own Feature flags page.
func (m *Manager) consoleSetFlag(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	operator := who.login
	var req struct {
		Flag         string `json:"flag"`
		On           *bool  `json:"on"`
		Organisation int64  `json:"organisation"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil || json.Unmarshal(body, &req) != nil || req.On == nil {
		consoleError(w, http.StatusBadRequest, "flag and on are required")
		return
	}
	k := featureflag.Key(req.Flag)
	if _, known := featureflag.Lookup(k); !known {
		consoleError(w, http.StatusNotFound, "no such feature flag")
		return
	}
	ctx := r.Context()
	// Switching one account is acting on a customer.
	if req.Organisation != allAccounts && !who.can(permCustomersView) {
		notAllowed(w, r)
		return
	}
	switch {
	case req.Organisation == DefaultOrg || req.Organisation < 0:
		consoleError(w, http.StatusBadRequest, "the first organisation's flags are set on its own Feature flags page")
		return
	case req.Organisation != allAccounts:
		var n int
		if err := m.central.QueryRowContext(ctx, `SELECT COUNT(*) FROM organisations WHERE id = ?`, req.Organisation).Scan(&n); err != nil || n == 0 {
			consoleError(w, http.StatusNotFound, "no such organisation")
			return
		}
	}
	var name string
	if req.Organisation != allAccounts {
		_ = m.central.QueryRowContext(ctx, `SELECT name FROM organisations WHERE id = ?`, req.Organisation).Scan(&name)
	}
	state := "off"
	if *req.On {
		state = "on"
	}
	was, ok := m.flagWas(ctx, req.Organisation, k)
	if !ok {
		consoleError(w, http.StatusInternalServerError, "could not change the flag")
		return
	}
	rec, err := m.note(ctx, operator, consoleRecord{action: "account_feature", org: req.Organisation, orgName: name,
		detail: string(k) + ": " + state, before: was, after: state})
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not change the flag")
		return
	}
	if err := m.setFlag(ctx, req.Organisation, k, *req.On, operator); err != nil {
		m.amend(ctx, rec, "not done")
		m.logger.ErrorContext(ctx, "console: set flag", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not change the flag")
		return
	}
	m.consoleFlags(w, r, who)
}
