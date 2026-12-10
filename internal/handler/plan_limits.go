package handler

import (
	"context"
	"fmt"

	"github.com/calnode/calnode/internal/plan"
)

// Plan limits (SPEC-settings-entitlements, step 1). Which plan an account is on is the
// service operator's to decide, from the central database (internal/orgs/plans.go); what a
// plan allows is internal/plan. This file is where the two meet a request.
//
// Only the counts of new things are limited. Nothing an account already has is removed or
// stops working when it is over a limit: it is only refused one more.

// PlanInfo is an account's plan and what it allows, as in force now.
type PlanInfo struct {
	Plan   plan.Name   `json:"plan"`
	Limits plan.Limits `json:"limits"`
}

// SetAccountPlan hands this organisation's plan to the service operator: f says what it is
// on. Without it (the operator's own account, a self-hosted install) nothing is limited.
func (h *Handler) SetAccountPlan(f func(ctx context.Context) PlanInfo) { h.accountPlan = f }

// planNow is the account's plan as in force for this request.
func (h *Handler) planNow(ctx context.Context) PlanInfo {
	if h.accountPlan == nil {
		return PlanInfo{Plan: plan.Pro, Limits: plan.Unlimited}
	}
	return h.accountPlan(ctx)
}

// PlanUsage is how much of its limits an account uses: active personal links and calendar
// connections, all of its people together. For the console and the web app.
type PlanUsage struct {
	ActiveLinks int `json:"active_links"`
	Calendars   int `json:"calendars"`
}

// Usage counts what the account has now.
func (h *Handler) Usage(ctx context.Context) (PlanUsage, error) {
	var u PlanUsage
	n, err := h.personalLinks().CountActive(ctx)
	if err != nil {
		return u, err
	}
	u.ActiveLinks = n
	if err := h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM calendar_connections`).Scan(&u.Calendars); err != nil {
		return u, fmt.Errorf("plan usage: calendars: %w", err)
	}
	return u, nil
}

// linkLimitWords is the plain sentence for a new link refused by the plan. It names no
// price and no button: an AI app shows it as it is (ChatGPT may not sell inside the app),
// and the web app adds its own Upgrade button next to it once payment exists.
// It counts what the account really has: one moved down a plan can have more than it allows.
func (h *Handler) linkLimitWords(ctx context.Context) string {
	p := h.planNow(ctx)
	max := p.Limits.ActiveLinks
	n, err := h.personalLinks().CountActive(ctx)
	if err != nil || n <= max {
		return fmt.Sprintf("No link was made: you have %d active personal links, the most the %s plan allows. "+
			"Cancel one, or wait until one is booked or runs out, then try again.", max, p.Plan.Label())
	}
	return fmt.Sprintf("No link was made: you have %d active personal links, and the %s plan allows %d. "+
		"Those keep working; a new one can be made once fewer than %d are active.", n, p.Plan.Label(), max, max)
}

// calendarLimitWords is the plain sentence for a calendar connection refused by the plan.
func (h *Handler) calendarLimitWords(ctx context.Context) string {
	p := h.planNow(ctx)
	var n int
	_ = h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM calendar_connections`).Scan(&n)
	if p.Limits.Calendars == 1 && n > 1 {
		return fmt.Sprintf("The %s plan connects one calendar account, and %d are connected. "+
			"They keep working; to connect another, disconnect until one is left.", p.Plan.Label(), n)
	}
	if p.Limits.Calendars == 1 {
		return fmt.Sprintf("The %s plan connects one calendar account, and one is already connected. "+
			"To use a different one, disconnect the current one first.", p.Plan.Label())
	}
	return fmt.Sprintf("The %s plan connects up to %d calendar accounts, and that many are connected. "+
		"Disconnect one first to connect another.", p.Plan.Label(), p.Limits.Calendars)
}

// calendarRoomForNew reports whether the account may connect one more calendar account.
// A reconnection of an account already there is decided where it is saved
// (connstore.ResolveFlags), since only then is the account known.
func (h *Handler) calendarRoomForNew(ctx context.Context) (bool, error) {
	max := h.planNow(ctx).Limits.Calendars
	if max <= 0 {
		return true, nil
	}
	var n int
	if err := h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM calendar_connections`).Scan(&n); err != nil {
		return false, fmt.Errorf("plan: count calendars: %w", err)
	}
	return n < max, nil
}
