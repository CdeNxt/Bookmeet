package orgs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/billing"
	"github.com/calnode/calnode/internal/plan"
)

// Paying for Pro (SPEC-settings-entitlements, step 3), against a stand-in Stripe.

const (
	testPriceMonthly = "price_bm_month"
	testPriceYearly  = "price_bm_year"
	testWebhookKey   = "whsec_test_billing"
)

// fakeStripe answers the few Stripe calls billing makes, from what it has been told.
type fakeStripe struct {
	mu       sync.Mutex
	sessions map[string]map[string]any
	subs     map[string]map[string]any
	forms    []map[string]string
	n        int
	// checkoutBase is where Checkout's page is said to be (the proof lab serves its own).
	checkoutBase string
	success      map[string]string // session id -> its success_url
}

func newFakeStripe(t *testing.T) (*fakeStripe, *httptest.Server) {
	f := &fakeStripe{sessions: map[string]map[string]any{}, subs: map[string]map[string]any{},
		checkoutBase: "https://checkout.stripe.test/", success: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeStripe) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = r.ParseForm()
	form := map[string]string{}
	for k, v := range r.PostForm {
		form[k] = v[0]
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == "POST" && r.URL.Path == "/v1/checkout/sessions":
		f.forms = append(f.forms, form)
		f.n++
		id := fmt.Sprintf("cs_test_%d", f.n)
		f.success[id] = form["success_url"]
		f.sessions[id] = map[string]any{"id": id, "mode": "subscription", "url": f.checkoutBase + id,
			"client_reference_id": form["client_reference_id"],
			"metadata":            map[string]string{"app": form["metadata[app]"], "org_id": form["metadata[org_id]"]},
			"price":               form["line_items[0][price]"]}
		_ = json.NewEncoder(w).Encode(f.sessions[id])
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
		s := f.sessions[strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")]
		if s == nil {
			http.Error(w, `{"error":{"message":"no such session"}}`, 404)
			return
		}
		out := map[string]any{}
		for k, v := range s {
			out[k] = v
		}
		if sub, ok := s["subscription"].(string); ok && r.URL.Query().Get("expand[]") == "subscription" {
			out["subscription"] = f.subs[sub]
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/subscriptions/"):
		s := f.subs[strings.TrimPrefix(r.URL.Path, "/v1/subscriptions/")]
		if s == nil {
			http.Error(w, `{"error":{"message":"no such subscription"}}`, 404)
			return
		}
		_ = json.NewEncoder(w).Encode(s)
	case r.Method == "POST" && r.URL.Path == "/v1/test_helpers/test_clocks":
		f.forms = append(f.forms, form)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "clock_1"})
	case r.Method == "POST" && r.URL.Path == "/v1/customers":
		f.forms = append(f.forms, form)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "cus_clocked"})
	case r.Method == "POST" && r.URL.Path == "/v1/billing_portal/sessions":
		f.forms = append(f.forms, form)
		_ = json.NewEncoder(w).Encode(map[string]string{"url": "https://billing.stripe.test/p/" + form["customer"]})
	default:
		http.Error(w, "not here", 404)
	}
}

// pay completes a session as Stripe does when a test card is used: a customer and an
// active subscription for the session's organisation and price.
func (f *fakeStripe) pay(sessionID, status string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[sessionID]
	meta := s["metadata"].(map[string]string)
	subID := "sub_" + sessionID
	f.subs[subID] = subscription(subID, "cus_"+meta["org_id"], status, s["price"].(string), meta["org_id"], false)
	s["subscription"] = subID
	s["customer"] = "cus_" + meta["org_id"]
	s["status"] = "complete"
	return subID
}

func (f *fakeStripe) set(subID, status string, cancelAtEnd bool) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.subs[subID]
	s["status"], s["cancel_at_period_end"] = status, cancelAtEnd
	return s
}

func subscription(id, customer, status, price, org string, cancelAtEnd bool) map[string]any {
	return map[string]any{"id": id, "customer": customer, "status": status, "cancel_at_period_end": cancelAtEnd,
		"current_period_end": time.Now().Add(30 * 24 * time.Hour).Unix(),
		"metadata":           map[string]string{"app": "bookmeet", "org_id": org},
		"items":              map[string]any{"data": []any{map[string]any{"price": map[string]string{"id": price}}}}}
}

// billingWorld is the two-organisation world with billing on against the stand-in.
func billingWorld(t *testing.T) (*world, *tenant, *fakeStripe) {
	t.Setenv("BOOKMEET_BILLING_STRIPE_SECRET_KEY", "sk_test_stand_in")
	t.Setenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_MONTHLY", testPriceMonthly)
	t.Setenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_YEARLY", testPriceYearly)
	t.Setenv("BOOKMEET_BILLING_STRIPE_WEBHOOK_SECRET", testWebhookKey)
	w := newWorld(t)
	if w.m.bill == nil {
		t.Fatal("billing is off with a test key and both prices")
	}
	f, srv := newFakeStripe(t)
	w.m.bill.SetAPIBase(srv.URL)
	two := w.tenants[2]
	w.setPlan(two.id, "") // follows payment
	return w, two, f
}

// webhook sends one signed event, as Stripe does.
func (w *world) webhook(id, typ string, object any) int {
	w.t.Helper()
	body, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": map[string]any{"object": object}})
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(testWebhookKey))
	mac.Write([]byte(ts + "." + string(body)))
	rec := w.do("POST", BillingWebhookPath, string(body), map[string]string{
		"Stripe-Signature": "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil)), "Content-Type": "application/json"})
	return rec.Code
}

func (w *world) planName(org int64) plan.Name {
	w.forgetPlans()
	return w.m.planOf(context.Background(), org).Plan
}

func (w *world) forgetPlans() { w.m.forgetPlans() }

// checkout starts Checkout as the account's owner and returns the session id.
func (w *world) checkout(tn *tenant, interval string) string {
	w.t.Helper()
	out := w.call(tn, "POST", "/v1/billing/checkout", map[string]any{"interval": interval})
	u, _ := out["url"].(string)
	if !strings.HasPrefix(u, "https://checkout.stripe.test/") {
		w.t.Fatalf("checkout url %q", u)
	}
	return strings.TrimPrefix(u, "https://checkout.stripe.test/")
}

// Expect: a test card makes the account Pro on the success page, before any webhook.
func TestBilling_upgradeIsProOnTheSuccessPage(t *testing.T) {
	w, two, f := billingWorld(t)
	if w.planName(two.id) != plan.Free {
		t.Fatal("account 2 does not start Free")
	}
	id := w.checkout(two, "year")
	form := f.forms[len(f.forms)-1]
	if form["line_items[0][price]"] != testPriceYearly || form["metadata[org_id]"] != strconv.FormatInt(two.id, 10) ||
		form["subscription_data[metadata][org_id]"] != strconv.FormatInt(two.id, 10) || form["mode"] != "subscription" ||
		!strings.Contains(form["success_url"], "/admin/settings/plan?session_id={CHECKOUT_SESSION_ID}") {
		t.Fatalf("checkout asked Stripe for %v", form)
	}
	f.pay(id, "active")
	out := w.call(two, "POST", "/v1/billing/confirm", map[string]any{"session_id": id})
	if out["plan"] != "pro" {
		t.Fatalf("after the success page: %v", out)
	}
	if w.planName(two.id) != plan.Pro {
		t.Error("the account is not Pro after paying")
	}
	// Monthly is offered too.
	w2, three, f2 := billingWorld(t)
	_ = w2.checkout(three, "month")
	if f2.forms[len(f2.forms)-1]["line_items[0][price]"] != testPriceMonthly {
		t.Error("monthly checkout used the wrong price")
	}
}

// The address alone proves nothing: a session another account started is refused.
func TestBilling_aSessionFromAnotherAccountIsRefused(t *testing.T) {
	w, two, f := billingWorld(t)
	id := w.checkout(two, "month")
	f.pay(id, "active")
	f.mu.Lock()
	f.sessions[id]["metadata"] = map[string]string{"app": "bookmeet", "org_id": "999"}
	f.sessions[id]["client_reference_id"] = "999"
	f.mu.Unlock()
	if rec := w.do("POST", "/v1/billing/confirm", map[string]any{"session_id": id}, asKey(two.apiKey)); rec.Code != http.StatusForbidden {
		t.Fatalf("another account's session = %d %s; want 403", rec.Code, rec.Body)
	}
	if w.planName(two.id) != plan.Free {
		t.Error("another account's payment made this one Pro")
	}
}

// Expect: cancel returns it to Free at period end; a failed payment stays Pro while Stripe
// retries. Stripe moves the subscription; the webhooks carry it here.
func TestBilling_cancelAtPeriodEndAndFailedPayment(t *testing.T) {
	w, two, f := billingWorld(t)
	id := w.checkout(two, "month")
	sub := f.pay(id, "active")
	if code := w.webhook("evt_1", "checkout.session.completed", map[string]any{"id": id, "mode": "subscription",
		"subscription": sub, "client_reference_id": strconv.FormatInt(two.id, 10),
		"metadata": map[string]string{"app": "bookmeet", "org_id": strconv.FormatInt(two.id, 10)}}); code != 200 {
		t.Fatalf("checkout.session.completed = %d", code)
	}
	if w.planName(two.id) != plan.Pro {
		t.Fatal("not Pro after checkout.session.completed")
	}
	// Failed payment: Stripe marks it past_due and retries. Still Pro.
	f.set(sub, "past_due", false)
	if code := w.webhook("evt_2", "invoice.payment_failed", map[string]any{"subscription": sub}); code != 200 {
		t.Fatalf("invoice.payment_failed = %d", code)
	}
	if w.planName(two.id) != plan.Pro {
		t.Error("a failed payment while Stripe retries made the account Free")
	}
	// Cancelled in the portal: Pro until the period ends...
	if code := w.webhook("evt_3", "customer.subscription.updated", f.set(sub, "active", true)); code != 200 {
		t.Fatalf("subscription.updated = %d", code)
	}
	st := w.call(two, "GET", "/v1/billing", nil)["billing"].(map[string]any)
	if w.planName(two.id) != plan.Pro || st["cancel_at_period_end"] != true || st["period_end"] == "" {
		t.Errorf("cancelled, before period end: plan %s, %v", w.planName(two.id), st)
	}
	// ...then Free.
	if code := w.webhook("evt_4", "customer.subscription.deleted", f.set(sub, "canceled", false)); code != 200 {
		t.Fatalf("subscription.deleted = %d", code)
	}
	if w.planName(two.id) != plan.Free {
		t.Error("after the period ended the account is not Free")
	}
	// Retries run out: unpaid is Free too.
	if code := w.webhook("evt_5", "customer.subscription.updated", f.set(sub, "unpaid", false)); code != 200 || w.planName(two.id) != plan.Free {
		t.Error("unpaid is not Free")
	}
}

// Stripe does not deliver in order. A late customer.subscription.created, carrying the
// "incomplete" snapshot from before payment, arrives after the success page made the
// account Pro: it must not make a payer Free. (Maya, step 3 review round 1.)
func TestBilling_aLateSnapshotDoesNotUndoPayment(t *testing.T) {
	w, two, f := billingWorld(t)
	id := w.checkout(two, "month")
	sub := f.pay(id, "active")
	w.call(two, "POST", "/v1/billing/confirm", map[string]any{"session_id": id})
	if w.planName(two.id) != plan.Pro {
		t.Fatal("not Pro after the success page")
	}
	late := subscription(sub, "cus_2", "incomplete", testPriceMonthly, strconv.FormatInt(two.id, 10), false)
	if code := w.webhook("evt_late_created", "customer.subscription.created", late); code != 200 {
		t.Fatalf("late created = %d", code)
	}
	if w.planName(two.id) != plan.Pro {
		t.Error("a late, out-of-order snapshot (incomplete) made a paying account Free")
	}
}

// An old, cancelled subscription (a late event, or a success link opened again) must not
// replace the account's newer, active one. (Maya, step 3 review round 1.)
func TestBilling_anOldSubscriptionDoesNotReplaceANewerOne(t *testing.T) {
	w, two, f := billingWorld(t)
	// First subscription, later cancelled.
	oldSession := w.checkout(two, "month")
	oldSub := f.pay(oldSession, "active")
	w.call(two, "POST", "/v1/billing/confirm", map[string]any{"session_id": oldSession})
	w.webhook("evt_old_gone", "customer.subscription.deleted", f.set(oldSub, "canceled", false))
	if w.planName(two.id) != plan.Free {
		t.Fatal("not Free after the first subscription ended")
	}
	// A new one, active.
	newSession := w.checkout(two, "year")
	f.pay(newSession, "active")
	w.call(two, "POST", "/v1/billing/confirm", map[string]any{"session_id": newSession})
	if w.planName(two.id) != plan.Pro {
		t.Fatal("not Pro after the second subscription")
	}
	// The old one's events arrive late, and its success link is opened again.
	if code := w.webhook("evt_old_late", "customer.subscription.updated", f.set(oldSub, "canceled", false)); code != 200 {
		t.Fatalf("late event for the old subscription = %d", code)
	}
	if rec := w.do("POST", "/v1/billing/confirm", map[string]any{"session_id": oldSession}, asKey(two.apiKey)); rec.Code != 200 {
		t.Fatalf("revisited old success link = %d %s", rec.Code, rec.Body)
	}
	if w.planName(two.id) != plan.Pro {
		t.Error("an old, cancelled subscription replaced the newer active one")
	}
	// The newer one itself still moves the account as Stripe says.
	if r, _ := w.m.billingRow(context.Background(), two.id); r.subscription != "sub_"+newSession {
		t.Errorf("the account follows %q; want the newer subscription", r.subscription)
	}
}

// A cancel from Stripe's portal may set cancel_at (a date) instead of cancel_at_period_end:
// either way the page says Pro until then.
func TestBilling_cancelAtIsShownLikeCancelAtPeriodEnd(t *testing.T) {
	w, two, f := billingWorld(t)
	id := w.checkout(two, "month")
	sub := f.pay(id, "active")
	w.call(two, "POST", "/v1/billing/confirm", map[string]any{"session_id": id})
	at := time.Now().Add(10 * 24 * time.Hour).Unix()
	f.mu.Lock()
	f.subs[sub]["cancel_at"] = at
	snap := f.subs[sub]
	f.mu.Unlock()
	w.webhook("evt_cancel_at", "customer.subscription.updated", snap)
	st := w.call(two, "GET", "/v1/billing", nil)["billing"].(map[string]any)
	if st["cancel_at_period_end"] != true || st["period_end"] != time.Unix(at, 0).UTC().Format(time.RFC3339) || w.planName(two.id) != plan.Pro {
		t.Errorf("cancel_at: %v, plan %s; want cancelled, Pro until that date", st, w.planName(two.id))
	}
}

// Test clocks (test mode): the first Checkout makes a customer on its own clock and uses
// it, so cancel and failed payment can be fast-forwarded in Stripe.
func TestBilling_testClocksPutTheCustomerOnAClock(t *testing.T) {
	t.Setenv("BOOKMEET_BILLING_TEST_CLOCKS", "yes")
	w, two, f := billingWorld(t)
	w.checkout(two, "month")
	var clock, customer, checkout map[string]string
	for _, form := range f.forms {
		switch {
		case form["frozen_time"] != "":
			clock = form
		case form["test_clock"] != "":
			customer = form
		case form["mode"] == "subscription":
			checkout = form
		}
	}
	if clock == nil || customer["test_clock"] != "clock_1" || checkout["customer"] != "cus_clocked" || checkout["customer_email"] != "" {
		t.Fatalf("clock %v, customer %v, checkout %v", clock, customer, checkout)
	}
	// Off unless asked, and never with a live key.
	if (billing.Config{SecretKey: "sk_live_x"}).TestClocks {
		t.Error("test clocks on with a live key")
	}
}

// The same webhook twice changes nothing the second time.
func TestBilling_theSameWebhookTwiceChangesNothing(t *testing.T) {
	w, two, f := billingWorld(t)
	id := w.checkout(two, "month")
	sub := f.pay(id, "active")
	active := subscription(sub, "cus_2", "active", testPriceMonthly, strconv.FormatInt(two.id, 10), false)
	if w.webhook("evt_a", "customer.subscription.updated", active) != 200 || w.planName(two.id) != plan.Pro {
		t.Fatal("first event did not make it Pro")
	}
	if w.webhook("evt_b", "customer.subscription.deleted", f.set(sub, "canceled", false)) != 200 || w.planName(two.id) != plan.Free {
		t.Fatal("cancel did not make it Free")
	}
	// Stripe sends the first event again (it retries until it hears 200). Even with Stripe
	// briefly saying active again, an event already acted on is not acted on twice.
	f.set(sub, "active", false)
	if code := w.webhook("evt_a", "customer.subscription.updated", active); code != 200 {
		t.Fatalf("a repeated event = %d; want 200", code)
	}
	if w.planName(two.id) != plan.Free {
		t.Error("the same event a second time changed the plan")
	}
}

// An event with another product's price (the Stripe account is shared) changes nothing,
// and neither does one that names no BookMeet account.
func TestBilling_anotherProductsEventChangesNothing(t *testing.T) {
	w, two, _ := billingWorld(t)
	org := strconv.FormatInt(two.id, 10)
	if w.webhook("evt_x", "customer.subscription.created", subscription("sub_x", "cus_x", "active", "price_adodado_thing", org, false)) != 200 {
		t.Fatal("another product's event was not acknowledged")
	}
	foreign := subscription("sub_y", "cus_y", "active", testPriceMonthly, org, false)
	foreign["metadata"] = map[string]string{"app": "adodado"}
	if w.webhook("evt_y", "customer.subscription.created", foreign) != 200 {
		t.Fatal("an event naming no BookMeet account was not acknowledged")
	}
	if w.planName(two.id) != plan.Free || w.count(`SELECT COUNT(*) FROM billing_accounts`) != 0 {
		t.Error("an event that is not BookMeet's changed an account")
	}
	// A forged one is refused outright.
	rec := w.do("POST", BillingWebhookPath, `{"id":"evt_f","type":"customer.subscription.created"}`,
		map[string]string{"Stripe-Signature": "t=1,v1=00"})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unsigned event = %d; want 400", rec.Code)
	}
}

// The console's choice beats Stripe's status; the operator's own account never pays.
func TestBilling_consoleChoiceBeatsStripe(t *testing.T) {
	w, two, f := billingWorld(t)
	id := w.checkout(two, "month")
	f.pay(id, "active")
	w.call(two, "POST", "/v1/billing/confirm", map[string]any{"session_id": id})
	w.setPlan(two.id, "free")
	if w.planName(two.id) != plan.Free {
		t.Error("the console's Free did not beat a paid subscription")
	}
	if rec := w.do("POST", "/v1/billing/checkout", map[string]any{"interval": "month"}, asKey(w.tenants[1].apiKey)); rec.Code != http.StatusNotFound {
		t.Errorf("organisation 1 checkout = %d; want 404 (always Pro, nothing to buy)", rec.Code)
	}
}

// Stripe unreachable: booking still works, the plan stands, and nothing pretends to be paid.
func TestBilling_stripeUnreachableBookingStillWorks(t *testing.T) {
	w, two, _ := billingWorld(t)
	w.m.bill.SetAPIBase("http://127.0.0.1:1")
	if rec := w.do("POST", "/v1/billing/checkout", map[string]any{"interval": "month"}, asKey(two.apiKey)); rec.Code != http.StatusBadGateway {
		t.Errorf("checkout with Stripe down = %d; want 502", rec.Code)
	}
	if code := w.webhook("evt_down", "invoice.paid", map[string]any{"subscription": "sub_z"}); code != http.StatusServiceUnavailable {
		t.Errorf("a webhook that needs Stripe, with Stripe down = %d; want 503 so Stripe sends it again", code)
	}
	w.book(two, "guest-while-stripe-is-down@example.com")
	if w.planName(two.id) != plan.Free {
		t.Error("the plan moved while Stripe was down")
	}
}

// A live key is refused on staging: billing stays off and says so; nothing else stops.
func TestBilling_aLiveKeyIsRefused(t *testing.T) {
	if err := (billing.Config{SecretKey: "sk_live_abc"}).Check(); err != billing.ErrLiveKey {
		t.Errorf("live key: %v; want ErrLiveKey", err)
	}
	t.Setenv("BOOKMEET_BILLING_STRIPE_SECRET_KEY", "sk_live_not_allowed")
	t.Setenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_MONTHLY", testPriceMonthly)
	t.Setenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_YEARLY", testPriceYearly)
	w := newWorld(t)
	if w.m.bill != nil {
		t.Fatal("billing came on with a live key")
	}
	st := w.call(w.tenants[2], "GET", "/v1/billing", nil)["billing"].(map[string]any)
	if st["available"] != false {
		t.Errorf("billing status with a live key: %v; want not available", st)
	}
	w.book(w.tenants[2], "guest-live-key@example.com")
}
