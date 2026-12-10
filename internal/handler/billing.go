package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/calnode/calnode/internal/plan"
)

// Paying for Pro (SPEC-settings-entitlements, step 3). The account's side: see its plan,
// start Checkout, confirm on return, and open Stripe's billing portal. The Stripe side lives
// with the organisations (orgs/billing.go), which hands each hosted account a Billing.

// Billing is one account's billing, as the organisations give it.
type Billing interface {
	Status(ctx context.Context) (BillingStatus, error)
	Checkout(ctx context.Context, interval, email, base string) (url string, err error)
	Confirm(ctx context.Context, sessionID string) error
	Portal(ctx context.Context, base string) (url string, err error)
}

// BillingStatus is what Stripe last said about this account's subscription.
type BillingStatus struct {
	Available         bool   `json:"available"`            // upgrading can be offered here
	Status            string `json:"status"`               // Stripe's subscription status; "" for none
	Interval          string `json:"interval"`             // "month" | "year" | ""
	PeriodEnd         string `json:"period_end"`           // RFC 3339; "" for none
	CancelAtPeriodEnd bool   `json:"cancel_at_period_end"` // cancelled, Pro until PeriodEnd
	HasCustomer       bool   `json:"has_customer"`         // the billing portal can open
	SetByOperator     bool   `json:"set_by_operator"`      // the console chose this plan
}

var (
	ErrBillingOff  = errors.New("billing is not set up")
	ErrAlreadyPaid = errors.New("this account already pays for Pro")
	ErrNotYours    = errors.New("that payment is not this account's")
)

// SetBilling gives a hosted account its billing. Without it (an account on its own
// install, or organisation 1) there is nothing to buy.
func (h *Handler) SetBilling(b Billing) { h.billing = b }

// GetBilling handles GET /v1/billing: the plan, what it allows, what the account uses, and
// its subscription. Admins only.
func (h *Handler) GetBilling(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	p := h.planNow(ctx)
	out := map[string]any{"plan": p.Plan, "limits": p.Limits, "plans": map[string]plan.Limits{
		string(plan.Free): plan.For(plan.Free), string(plan.Pro): plan.For(plan.Pro),
	}}
	if u, err := h.Usage(ctx); err == nil {
		out["usage"] = u
	}
	if h.billing != nil {
		st, err := h.billing.Status(ctx)
		if err != nil {
			h.logger.ErrorContext(ctx, "billing: status", "error", err)
		}
		out["billing"] = st
	} else {
		out["billing"] = BillingStatus{}
	}
	h.writeJSON(w, http.StatusOK, out)
}

// StartCheckout handles POST /v1/billing/checkout {"interval": "month" | "year"}.
func (h *Handler) StartCheckout(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Interval string `json:"interval"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in)
	if in.Interval != "month" && in.Interval != "year" {
		h.writeError(w, http.StatusBadRequest, "interval must be month or year")
		return
	}
	if h.billing == nil {
		h.writeError(w, http.StatusNotFound, ErrBillingOff.Error())
		return
	}
	url, err := h.billing.Checkout(r.Context(), in.Interval, user.Email, h.publicURL())
	if !h.billingFailed(w, r, err) {
		h.writeJSON(w, http.StatusOK, map[string]string{"url": url})
	}
}

// ConfirmCheckout handles POST /v1/billing/confirm {"session_id": "..."}: on return from
// Checkout the server asks Stripe about the session, so Pro does not wait for a webhook.
func (h *Handler) ConfirmCheckout(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		SessionID string `json:"session_id"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in)
	if in.SessionID == "" || len(in.SessionID) > 200 {
		h.writeError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	if h.billing == nil {
		h.writeError(w, http.StatusNotFound, ErrBillingOff.Error())
		return
	}
	if h.billingFailed(w, r, h.billing.Confirm(r.Context(), in.SessionID)) {
		return
	}
	h.GetBilling(w, r)
}

// OpenPortal handles POST /v1/billing/portal: Stripe's page to change card, switch between
// monthly and yearly, see invoices, or cancel.
func (h *Handler) OpenPortal(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if h.billing == nil {
		h.writeError(w, http.StatusNotFound, ErrBillingOff.Error())
		return
	}
	url, err := h.billing.Portal(r.Context(), h.publicURL())
	if !h.billingFailed(w, r, err) {
		h.writeJSON(w, http.StatusOK, map[string]string{"url": url})
	}
}

func (h *Handler) billingFailed(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrBillingOff):
		h.writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrAlreadyPaid):
		h.writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNotYours):
		h.writeError(w, http.StatusForbidden, err.Error())
	default:
		h.logger.ErrorContext(r.Context(), "billing: stripe", "error", err)
		h.writeError(w, http.StatusBadGateway, "Stripe could not be reached. Nothing was charged; try again in a minute.")
	}
	return true
}
