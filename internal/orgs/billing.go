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

	"github.com/calnode/calnode/internal/billing"
	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/plan"
)

// Paying for Pro (SPEC-settings-entitlements, step 3). One Stripe account for the whole
// service. What an account pays for comes only from Stripe: the success page asks Stripe
// about the session (never trusting the address alone), and after that signed webhooks
// keep it current. The console's choice still beats it (plans.go).
//
// The Stripe account is shared with another business, so only events for BookMeet's own
// prices, naming an organisation, change anything.
const billingSchema = `
CREATE TABLE IF NOT EXISTS billing_accounts (
    org_id               INTEGER PRIMARY KEY,
    customer_id          TEXT NOT NULL DEFAULT '',
    subscription_id      TEXT NOT NULL DEFAULT '',
    status               TEXT NOT NULL DEFAULT '',  -- Stripe's subscription status
    price_id             TEXT NOT NULL DEFAULT '',
    period_end           TEXT NOT NULL DEFAULT '',
    cancel_at_period_end INTEGER NOT NULL DEFAULT 0,
    updated_at           TEXT NOT NULL
);
-- Every webhook event acted on, so the same one twice changes nothing the second time.
CREATE TABLE IF NOT EXISTS billing_events (
    event_id    TEXT PRIMARY KEY,
    type        TEXT NOT NULL,
    org_id      INTEGER NOT NULL DEFAULT 0,
    received_at TEXT NOT NULL
);
`

// BillingWebhookPath is where Stripe sends BookMeet's subscription events. It is not
// /v1/stripe/webhook, which belongs to an organisation's own booking payments.
const BillingWebhookPath = "/v1/billing/stripe/webhook"

// startBilling reads the Stripe settings. A live key where live is not allowed is refused,
// loudly, and billing stays off; nothing else stops.
func (m *Manager) startBilling(ctx context.Context) {
	cfg, err := billing.FromEnv()
	if err != nil {
		m.logger.ErrorContext(ctx, "billing: off", "error", err)
		return
	}
	if !cfg.Enabled() {
		m.logger.InfoContext(ctx, "billing: off (no Stripe key or prices)")
		return
	}
	m.bill = billing.NewClient(cfg)
	m.logger.InfoContext(ctx, "billing: on", "webhook", cfg.WebhookSecret != "")
}

// paidAccounts lists the organisations whose BookMeet subscription is in a Pro state.
func (m *Manager) paidAccounts(ctx context.Context) (map[int64]bool, error) {
	rows, err := m.central.QueryContext(ctx, `SELECT org_id, status FROM billing_accounts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		var status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		if billing.ProStatus(status) {
			out[id] = true
		}
	}
	return out, rows.Err()
}

type billingRow struct {
	customer, subscription, status, price, periodEnd string
	cancelAtEnd                                      bool
}

func (m *Manager) billingRow(ctx context.Context, org int64) (billingRow, error) {
	var r billingRow
	var cancel int
	err := m.central.QueryRowContext(ctx, `
		SELECT customer_id, subscription_id, status, price_id, period_end, cancel_at_period_end
		FROM billing_accounts WHERE org_id = ?`, org).Scan(&r.customer, &r.subscription, &r.status, &r.price, &r.periodEnd, &cancel)
	if errors.Is(err, sql.ErrNoRows) {
		return billingRow{}, nil
	}
	r.cancelAtEnd = cancel != 0
	return r, err
}

// applySubscription records what Stripe says about one organisation's subscription: its
// current state, so applying it again changes nothing. One rule guards the account against
// old news (step 3 review): a subscription that is not Pro never replaces a different one
// that is. A late event for an old, cancelled subscription, or its success link opened
// again, leaves the newer active one alone.
func (m *Manager) applySubscription(ctx context.Context, org int64, sub *billing.Subscription) error {
	if sub == nil || org <= 0 || org == DefaultOrg || !m.bill.Config().Ours(sub.Price()) {
		return nil // not ours to act on
	}
	if !billing.ProStatus(sub.Status) {
		cur, err := m.billingRow(ctx, org)
		if err != nil {
			return err
		}
		if cur.subscription != "" && cur.subscription != sub.ID && billing.ProStatus(cur.status) {
			m.logger.InfoContext(ctx, "billing: kept the active subscription over an older one",
				"organisation", org, "kept", cur.subscription, "ignored", sub.ID, "ignored_status", sub.Status)
			return nil
		}
	}
	end := ""
	if t := sub.PeriodEnd(); !t.IsZero() {
		end = t.Format(time.RFC3339)
	}
	cancel := 0
	if sub.Cancelling() {
		cancel = 1
	}
	if _, err := m.central.ExecContext(ctx, `
		INSERT INTO billing_accounts (org_id, customer_id, subscription_id, status, price_id, period_end, cancel_at_period_end, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (org_id) DO UPDATE SET customer_id = excluded.customer_id, subscription_id = excluded.subscription_id,
		  status = excluded.status, price_id = excluded.price_id, period_end = excluded.period_end,
		  cancel_at_period_end = excluded.cancel_at_period_end, updated_at = excluded.updated_at`,
		org, sub.Customer, sub.ID, sub.Status, sub.Price(), end, cancel, now()); err != nil {
		return err
	}
	m.forgetPlans()
	return nil
}

// orgOf reads the organisation BookMeet wrote on a session or subscription.
func orgOf(meta map[string]string, ref string) int64 {
	if meta["app"] != "bookmeet" {
		return 0
	}
	if id, err := strconv.ParseInt(meta["org_id"], 10, 64); err == nil && id > 0 {
		return id
	}
	id, _ := strconv.ParseInt(ref, 10, 64)
	return id
}

// billingWebhook handles Stripe's events for BookMeet's subscriptions.
func (m *Manager) billingWebhook(w http.ResponseWriter, r *http.Request) {
	if m.bill == nil {
		http.Error(w, "billing is not set up", http.StatusNotFound)
		return
	}
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "too large", http.StatusRequestEntityTooLarge)
		return
	}
	ev, err := m.bill.Verify(payload, r.Header.Get("Stripe-Signature"), time.Now())
	if err != nil {
		m.logger.WarnContext(r.Context(), "billing webhook: refused", "error", err)
		http.Error(w, "bad signature", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var seen int
	_ = m.central.QueryRowContext(ctx, `SELECT COUNT(*) FROM billing_events WHERE event_id = ?`, ev.ID).Scan(&seen)
	if seen > 0 {
		w.WriteHeader(http.StatusOK) // the same event again: done already
		return
	}
	org, sub, err := m.subscriptionFor(ctx, ev.Type, ev.Data.Object)
	if err != nil {
		// Stripe could not be asked: say so, and Stripe sends it again later.
		m.logger.WarnContext(ctx, "billing webhook: not applied", "type", ev.Type, "error", err)
		http.Error(w, "try again", http.StatusServiceUnavailable)
		return
	}
	if org != 0 && sub != nil {
		if err := m.applySubscription(ctx, org, sub); err != nil {
			m.logger.ErrorContext(ctx, "billing webhook: save", "error", err)
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
	}
	_, _ = m.central.ExecContext(ctx, `INSERT OR IGNORE INTO billing_events (event_id, type, org_id, received_at) VALUES (?, ?, ?, ?)`,
		ev.ID, ev.Type, org, now())
	w.WriteHeader(http.StatusOK)
}

// subscriptionFor finds the organisation and the current subscription an event is about.
// An event that is not BookMeet's returns org 0 and changes nothing.
func (m *Manager) subscriptionFor(ctx context.Context, typ string, object json.RawMessage) (int64, *billing.Subscription, error) {
	switch {
	case strings.HasPrefix(typ, "customer.subscription."):
		// The snapshot in the event is only used to see whose it is. Stripe does not deliver
		// in order, so what is applied is the subscription as Stripe has it now (step 3
		// review): a late "created" (incomplete) must not undo a payment.
		var snap billing.Subscription
		if err := json.Unmarshal(object, &snap); err != nil || snap.ID == "" {
			return 0, nil, nil
		}
		org := orgOf(snap.Metadata, "")
		if org == 0 || !m.bill.Config().Ours(snap.Price()) {
			return 0, nil, nil // not BookMeet's: Stripe is not asked
		}
		sub, err := m.bill.GetSubscription(ctx, snap.ID)
		if err != nil {
			return 0, nil, err
		}
		return org, sub, nil
	case typ == "checkout.session.completed":
		var s billing.Session
		if err := json.Unmarshal(object, &s); err != nil || s.Mode != "subscription" {
			return 0, nil, nil
		}
		org := orgOf(s.Metadata, s.ClientReferenceID)
		if org == 0 || s.SubscriptionID() == "" {
			return 0, nil, nil
		}
		sub, err := m.bill.GetSubscription(ctx, s.SubscriptionID())
		if err != nil {
			return 0, nil, err
		}
		return org, sub, nil
	case typ == "invoice.paid" || typ == "invoice.payment_failed":
		var inv struct {
			Subscription string `json:"subscription"`
			Parent       struct {
				SubscriptionDetails struct {
					Subscription string `json:"subscription"`
				} `json:"subscription_details"`
			} `json:"parent"`
		}
		if err := json.Unmarshal(object, &inv); err != nil {
			return 0, nil, nil
		}
		id := inv.Subscription
		if id == "" {
			id = inv.Parent.SubscriptionDetails.Subscription
		}
		if id == "" {
			return 0, nil, nil
		}
		sub, err := m.bill.GetSubscription(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		return orgOf(sub.Metadata, ""), sub, nil
	}
	return 0, nil, nil
}

// orgBilling is one organisation's view of billing, given to its handler.
type orgBilling struct {
	m   *Manager
	org int64
}

var _ handler.Billing = (*orgBilling)(nil)

func (b *orgBilling) Status(ctx context.Context) (handler.BillingStatus, error) {
	st := handler.BillingStatus{Available: b.m.bill != nil}
	r, err := b.m.billingRow(ctx, b.org)
	if err != nil {
		return st, err
	}
	st.Status, st.CancelAtPeriodEnd, st.PeriodEnd = r.status, r.cancelAtEnd, r.periodEnd
	st.HasCustomer = r.customer != ""
	if b.m.bill != nil {
		switch r.price {
		case b.m.bill.Config().PriceMonthly:
			st.Interval = "month"
		case b.m.bill.Config().PriceYearly:
			st.Interval = "year"
		}
	}
	rows, ok := b.m.planRows(ctx)
	if ok && plan.Known(rows[b.org].override) {
		st.SetByOperator = true
	}
	return st, nil
}

func (b *orgBilling) Checkout(ctx context.Context, interval, email, base string) (string, error) {
	if b.m.bill == nil {
		return "", handler.ErrBillingOff
	}
	price := b.m.bill.Config().PriceMonthly
	if interval == "year" {
		price = b.m.bill.Config().PriceYearly
	}
	r, err := b.m.billingRow(ctx, b.org)
	if err != nil {
		return "", err
	}
	if billing.ProStatus(r.status) {
		return "", handler.ErrAlreadyPaid
	}
	if r.customer == "" && b.m.bill.Config().TestClocks {
		// Test mode: the account's customer lives on its own test clock (see billing.Config).
		if r.customer, err = b.m.bill.ClockedCustomer(ctx, b.org, email, time.Now()); err != nil {
			return "", err
		}
		if _, err := b.m.central.ExecContext(ctx, `
			INSERT INTO billing_accounts (org_id, customer_id, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (org_id) DO UPDATE SET customer_id = excluded.customer_id, updated_at = excluded.updated_at`,
			b.org, r.customer, now()); err != nil {
			return "", err
		}
	}
	s, err := b.m.bill.Checkout(ctx, billing.CheckoutParams{
		OrgID: b.org, Price: price, Customer: r.customer, Email: email,
		SuccessURL: base + "/admin/settings/plan?session_id={CHECKOUT_SESSION_ID}",
		CancelURL:  base + "/admin/settings/plan",
	})
	if err != nil {
		return "", err
	}
	return s.URL, nil
}

func (b *orgBilling) Confirm(ctx context.Context, sessionID string) error {
	if b.m.bill == nil {
		return handler.ErrBillingOff
	}
	s, sub, err := b.m.bill.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	// Only a session this organisation started counts; the address alone proves nothing.
	if orgOf(s.Metadata, s.ClientReferenceID) != b.org {
		return handler.ErrNotYours
	}
	if sub == nil && s.SubscriptionID() != "" {
		if sub, err = b.m.bill.GetSubscription(ctx, s.SubscriptionID()); err != nil {
			return err
		}
	}
	return b.m.applySubscription(ctx, b.org, sub)
}

func (b *orgBilling) Portal(ctx context.Context, base string) (string, error) {
	if b.m.bill == nil {
		return "", handler.ErrBillingOff
	}
	r, err := b.m.billingRow(ctx, b.org)
	if err != nil {
		return "", err
	}
	if r.customer == "" {
		return "", handler.ErrNotYours
	}
	return b.m.bill.Portal(ctx, r.customer, base+"/admin/settings/plan")
}
