package orgs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/plan"
)

// Plans: which plan each account is on (SPEC-settings-entitlements, step 1). They live in
// the central database beside the account flags, and only the operator's console changes
// them. What a plan allows is internal/plan.
//
// What is in force for one account: the operator's own account (organisation 1) is always
// Pro. Otherwise the console's choice for it, then (from step 3) its Stripe subscription,
// then Free. The console may also give one account its own number for a limit (a one-off
// override), which beats the plan's.
//
// If the table cannot be read, nothing is limited: a broken read must never refuse a
// customer what they may have paid for. It is logged.
const plansSchema = `
CREATE TABLE IF NOT EXISTS account_plans (
    org_id          INTEGER PRIMARY KEY,
    override        TEXT NOT NULL DEFAULT '' CHECK (override IN ('', 'free', 'pro')), -- '': follow payment, else Free
    links_limit     INTEGER,                 -- NULL: the plan's; 0: no limit
    calendars_limit INTEGER,                 -- NULL: the plan's; 0: no limit
    note            TEXT NOT NULL DEFAULT '', -- why, in the operator's words
    set_by          TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL
);
-- One-off steps run on the central database, each once (startPlans).
CREATE TABLE IF NOT EXISTS central_steps (
    name    TEXT PRIMARY KEY,
    done_at TEXT NOT NULL
);
`

// betaPlansStep is the step that made every account there was when plans began Pro.
const betaPlansStep = "plans-begin-beta-accounts-pro"

// betaPlansBy is who the record names for it.
const betaPlansBy = "BookMeet (plans began)"

// startPlans runs once, the first time plans are deployed: every account that exists then
// gets a Pro override, recorded, so no beta account meets a limit or loses its logo (the
// owner's pick, 2026-12-10). An account made afterwards has no row and is Free.
func startPlans(ctx context.Context, central *sql.DB) error {
	tx, err := central.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO central_steps (name, done_at) VALUES (?, ?)`, betaPlansStep, now())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // done before
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM organisations WHERE id != ? ORDER BY id`, DefaultOrg)
	if err != nil {
		return err
	}
	type org struct {
		id   int64
		name string
	}
	var all []org
	for rows.Next() {
		var o org
		if err := rows.Scan(&o.id, &o.name); err != nil {
			_ = rows.Close()
			return err
		}
		all = append(all, o)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	at := now()
	for _, o := range all {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO account_plans (org_id, override, note, set_by, updated_at) VALUES (?, 'pro', ?, ?, ?)`,
			o.id, "Beta account when plans began", betaPlansBy, at); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO console_actions (operator, action, org_id, org_name, detail, before_state, after_state, at)
			VALUES (?, 'account_plan', ?, ?, ?, 'free', 'pro', ?)`,
			betaPlansBy, o.id, o.name, "plan: pro (beta account when plans began)", at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// plansFresh bounds how long a change made by another process takes to show. A change made
// from this process's console shows at once.
const plansFresh = 15 * time.Second

type planRow struct {
	override       plan.Name // "" when none
	paid           bool      // a BookMeet subscription in a Pro state (billing.ProStatus)
	links, cals    sql.NullInt64
	note, by, when string
}

type accountPlans struct {
	mu       sync.RWMutex
	ok       bool
	loadedAt time.Time
	rows     map[int64]planRow
}

func (m *Manager) planRows(ctx context.Context) (map[int64]planRow, bool) {
	p := &m.plans
	p.mu.RLock()
	if p.ok && time.Since(p.loadedAt) < plansFresh {
		defer p.mu.RUnlock()
		return p.rows, true
	}
	p.mu.RUnlock()
	rows, err := m.central.QueryContext(ctx,
		`SELECT org_id, override, links_limit, calendars_limit, note, set_by, updated_at FROM account_plans`)
	if err != nil {
		m.logger.WarnContext(ctx, "account plans: load failed, nothing is limited", "error", err)
		return nil, false
	}
	defer rows.Close()
	out := map[int64]planRow{}
	for rows.Next() {
		var id int64
		var r planRow
		var override string
		if err := rows.Scan(&id, &override, &r.links, &r.cals, &r.note, &r.by, &r.when); err != nil {
			m.logger.WarnContext(ctx, "account plans: load failed, nothing is limited", "error", err)
			return nil, false
		}
		r.override = plan.Name(override)
		out[id] = r
	}
	if err := rows.Err(); err != nil {
		m.logger.WarnContext(ctx, "account plans: load failed, nothing is limited", "error", err)
		return nil, false
	}
	paid, err := m.paidAccounts(ctx)
	if err != nil {
		m.logger.WarnContext(ctx, "account plans: load failed, nothing is limited", "error", err)
		return nil, false
	}
	for id := range paid {
		r := out[id]
		r.paid = true
		out[id] = r
	}
	p.mu.Lock()
	p.rows, p.ok, p.loadedAt = out, true, time.Now()
	p.mu.Unlock()
	return out, true
}

func (m *Manager) forgetPlans() {
	m.plans.mu.Lock()
	m.plans.ok = false
	m.plans.mu.Unlock()
}

// planOf is what one account is on and may have now.
func (m *Manager) planOf(ctx context.Context, org int64) handler.PlanInfo {
	if org == DefaultOrg {
		return handler.PlanInfo{Plan: plan.Pro, Limits: plan.Unlimited}
	}
	rows, ok := m.planRows(ctx)
	if !ok {
		return handler.PlanInfo{Plan: plan.Pro, Limits: plan.Unlimited}
	}
	r := rows[org]
	// The console's choice, then Stripe's status, then Free (spec).
	name := plan.Free
	switch {
	case plan.Known(r.override):
		name = r.override
	case r.paid:
		name = plan.Pro
	}
	limits := plan.For(name)
	if r.links.Valid {
		limits.ActiveLinks = int(r.links.Int64)
	}
	if r.cals.Valid {
		limits.Calendars = int(r.cals.Int64)
	}
	return handler.PlanInfo{Plan: name, Limits: limits}
}

// ── the console ─────────────────────────────────────────────────────────────

// consolePlan is one account's plan as the console shows it.
type consolePlan struct {
	handler.PlanInfo
	// Source says why it is on that plan: "operator" (organisation 1), "console" (set
	// here) or "default" (Free, nothing set).
	Source   string             `json:"source"`
	Override plan.Name          `json:"override"` // "" when the console has not chosen
	Own      ownLimits          `json:"own"`      // this account's own numbers; null: the plan's
	Plans    map[string]any     `json:"plans"`    // what each plan allows, for the screen
	Usage    *handler.PlanUsage `json:"usage"`    // nil when the account could not be read
	Note     string             `json:"note"`
	SetBy    string             `json:"set_by"`
	SetAt    string             `json:"set_at"`
}

type ownLimits struct {
	ActiveLinks *int `json:"active_links"`
	Calendars   *int `json:"calendars"`
}

func nullInt(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

// consolePlanOf builds the console's view of one loaded account's plan.
func (m *Manager) consolePlanOf(ctx context.Context, o *organisation) (*consolePlan, error) {
	rows, ok := m.planRows(ctx)
	if !ok {
		return nil, errors.New("could not read the plans")
	}
	r := rows[o.id]
	out := &consolePlan{
		PlanInfo: m.planOf(ctx, o.id), Override: r.override,
		Own:   ownLimits{ActiveLinks: nullInt(r.links), Calendars: nullInt(r.cals)},
		Plans: map[string]any{string(plan.Free): plan.For(plan.Free), string(plan.Pro): plan.For(plan.Pro)},
		Note:  r.note, SetBy: r.by, SetAt: r.when,
	}
	switch {
	case o.id == DefaultOrg:
		out.Source = "operator"
	case plan.Known(r.override):
		out.Source = "console"
	case r.paid:
		out.Source = "paid"
	default:
		out.Source = "default"
	}
	if u, err := o.handler.Usage(ctx); err == nil {
		out.Usage = &u
	} else {
		m.logger.ErrorContext(ctx, "console: plan usage", "organisation", o.id, "error", err)
	}
	return out, nil
}

func limitWord(n *int) string {
	switch {
	case n == nil:
		return "plan's"
	case *n == 0:
		return "no limit"
	}
	return strconv.Itoa(*n)
}

func planWords(override plan.Name, own ownLimits) string {
	p := "no choice (Free until paid)"
	if override != "" {
		p = string(override)
	}
	return fmt.Sprintf("plan: %s; links: %s; calendars: %s", p, limitWord(own.ActiveLinks), limitWord(own.Calendars))
}

// consoleSetPlan handles PUT /v1/console/customers/{id}/plan. Body: {"override": "" |
// "free" | "pro", "links": null | n, "calendars": null | n, "note": "..."}. Every field is
// set as sent: null is the plan's own number, 0 is no limit. The operator's own account is
// always Pro and is not set here. Recorded before it is done, as every console action.
func (m *Manager) consoleSetPlan(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	o, a, ok := m.customer(w, r)
	if !ok {
		return
	}
	if o.id == DefaultOrg {
		consoleError(w, http.StatusBadRequest, "the operator's own account is always Pro")
		return
	}
	var req struct {
		Override  string `json:"override"`
		Links     *int   `json:"links"`
		Calendars *int   `json:"calendars"`
		Note      string `json:"note"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil || json.Unmarshal(body, &req) != nil {
		consoleError(w, http.StatusBadRequest, "override, links, calendars and note are expected")
		return
	}
	if req.Override != "" && !plan.Known(plan.Name(req.Override)) {
		consoleError(w, http.StatusBadRequest, "no such plan")
		return
	}
	for _, n := range []*int{req.Links, req.Calendars} {
		if n != nil && (*n < 0 || *n > 100000) {
			consoleError(w, http.StatusBadRequest, "a limit is a number from 0 (no limit) up")
			return
		}
	}
	note := clip(req.Note, 300)
	ctx := r.Context()
	rows, ok := m.planRows(ctx)
	if !ok {
		consoleError(w, http.StatusInternalServerError, "could not read the plans")
		return
	}
	was := rows[o.id]
	before := planWords(was.override, ownLimits{ActiveLinks: nullInt(was.links), Calendars: nullInt(was.cals)})
	after := planWords(plan.Name(req.Override), ownLimits{ActiveLinks: req.Links, Calendars: req.Calendars})
	detail := after
	if note != "" {
		detail += " (" + note + ")"
	}
	rec, err := m.note(ctx, who.login, consoleRecord{action: "account_plan", org: o.id, orgName: a.Name,
		detail: detail, before: before, after: after})
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not change the plan")
		return
	}
	nullable := func(n *int) any {
		if n == nil {
			return nil
		}
		return *n
	}
	if _, err := m.central.ExecContext(ctx, `
		INSERT INTO account_plans (org_id, override, links_limit, calendars_limit, note, set_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (org_id) DO UPDATE SET override = excluded.override, links_limit = excluded.links_limit,
		  calendars_limit = excluded.calendars_limit, note = excluded.note, set_by = excluded.set_by, updated_at = excluded.updated_at`,
		o.id, req.Override, nullable(req.Links), nullable(req.Calendars), note, who.login, now()); err != nil {
		m.amend(ctx, rec, "not done")
		m.logger.ErrorContext(ctx, "console: set plan", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not change the plan")
		return
	}
	m.forgetPlans()
	out, err := m.consolePlanOf(ctx, o)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the plans")
		return
	}
	consoleJSON(w, http.StatusOK, out)
}
