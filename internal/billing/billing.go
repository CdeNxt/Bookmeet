// Package billing is BookMeet's own subscription with Stripe (SPEC-settings-entitlements,
// step 3): one Stripe account for the whole service, Checkout for upgrading, the billing
// portal for changing or cancelling, and signed webhooks. It is not internal/stripe, which
// takes one-off booking payments with each account's own keys.
package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/stripe"
)

// Config is read from the environment. Billing is off unless the key and both prices are set.
type Config struct {
	SecretKey     string // BOOKMEET_BILLING_STRIPE_SECRET_KEY
	PriceMonthly  string // BOOKMEET_BILLING_STRIPE_PRICE_PRO_MONTHLY
	PriceYearly   string // BOOKMEET_BILLING_STRIPE_PRICE_PRO_YEARLY
	WebhookSecret string // BOOKMEET_BILLING_STRIPE_WEBHOOK_SECRET
	AllowLive     bool   // BOOKMEET_BILLING_ALLOW_LIVE=yes; nothing sets it yet
	// TestClocks (BOOKMEET_BILLING_TEST_CLOCKS=yes, test keys only): an account's first
	// Checkout gets a new Stripe customer on its own test clock, so cancel and failed
	// payment can be fast-forwarded. Checkout cannot put the customer it makes on a clock.
	TestClocks bool
}

// ErrLiveKey refuses a live key where live payments are not allowed (staging, and
// everywhere until J says otherwise).
var ErrLiveKey = errors.New("billing: a live Stripe key is not allowed here; use a test key (sk_test_)")

// FromEnv reads the configuration. A live key without BOOKMEET_BILLING_ALLOW_LIVE=yes is
// refused: the error is returned and the config is empty, so billing stays off.
func FromEnv() (Config, error) {
	c := Config{
		SecretKey:     strings.TrimSpace(os.Getenv("BOOKMEET_BILLING_STRIPE_SECRET_KEY")),
		PriceMonthly:  strings.TrimSpace(os.Getenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_MONTHLY")),
		PriceYearly:   strings.TrimSpace(os.Getenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_YEARLY")),
		WebhookSecret: strings.TrimSpace(os.Getenv("BOOKMEET_BILLING_STRIPE_WEBHOOK_SECRET")),
		AllowLive:     os.Getenv("BOOKMEET_BILLING_ALLOW_LIVE") == "yes",
	}
	c.TestClocks = os.Getenv("BOOKMEET_BILLING_TEST_CLOCKS") == "yes" && strings.HasPrefix(c.SecretKey, "sk_test_")
	if err := c.Check(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Check refuses a live key unless live is allowed, and a key that is neither.
func (c Config) Check() error {
	switch {
	case c.SecretKey == "":
		return nil
	case strings.HasPrefix(c.SecretKey, "sk_live_") || strings.HasPrefix(c.SecretKey, "rk_live_"):
		if !c.AllowLive {
			return ErrLiveKey
		}
	case strings.HasPrefix(c.SecretKey, "sk_test_") || strings.HasPrefix(c.SecretKey, "rk_test_"):
	default:
		return errors.New("billing: BOOKMEET_BILLING_STRIPE_SECRET_KEY is not a Stripe secret key")
	}
	return nil
}

// Enabled reports whether upgrading can be offered.
func (c Config) Enabled() bool {
	return c.SecretKey != "" && c.PriceMonthly != "" && c.PriceYearly != ""
}

// Ours reports whether a price is one of BookMeet's. On a shared Stripe account every
// other price is someone else's business and is ignored.
func (c Config) Ours(price string) bool {
	return price != "" && (price == c.PriceMonthly || price == c.PriceYearly)
}

// ProStatus is the spec's rule: these Stripe subscription states are Pro; every other one
// (incomplete, incomplete_expired, unpaid, canceled, paused) is Free.
func ProStatus(status string) bool {
	switch status {
	case "active", "trialing", "past_due":
		return true
	}
	return false
}

// Client calls the few Stripe endpoints billing needs.
type Client struct {
	cfg  Config
	http *http.Client
	base string
}

func NewClient(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: 15 * time.Second}, base: "https://api.stripe.com"}
}

// SetAPIBase points the client at a stand-in Stripe (tests, the proof lab).
func (c *Client) SetAPIBase(u string) { c.base = strings.TrimRight(u, "/") }

func (c *Client) Config() Config { return c.cfg }

// Subscription is the part of a Stripe subscription billing reads.
type Subscription struct {
	ID                string            `json:"id"`
	Customer          string            `json:"customer"`
	Status            string            `json:"status"`
	CurrentPeriodEnd  int64             `json:"current_period_end"`
	CancelAtPeriodEnd bool              `json:"cancel_at_period_end"`
	CancelAt          int64             `json:"cancel_at"` // a portal cancel may set a date instead
	Metadata          map[string]string `json:"metadata"`
	Items             struct {
		Data []struct {
			CurrentPeriodEnd int64 `json:"current_period_end"`
			Price            struct {
				ID string `json:"id"`
			} `json:"price"`
		} `json:"data"`
	} `json:"items"`
}

// Price is the subscription's first price.
func (s *Subscription) Price() string {
	if len(s.Items.Data) == 0 {
		return ""
	}
	return s.Items.Data[0].Price.ID
}

// Cancelling reports whether the subscription is set to end: at the period's end, or on a
// date (cancel_at).
func (s *Subscription) Cancelling() bool { return s.CancelAtPeriodEnd || s.CancelAt > 0 }

// PeriodEnd is when Pro ends if nothing changes: the cancel date when one is set, else the
// end of the paid period (newer API versions keep that on the item).
func (s *Subscription) PeriodEnd() time.Time {
	if s.CancelAt > 0 {
		return time.Unix(s.CancelAt, 0).UTC()
	}
	end := s.CurrentPeriodEnd
	if end == 0 && len(s.Items.Data) > 0 {
		end = s.Items.Data[0].CurrentPeriodEnd
	}
	if end == 0 {
		return time.Time{}
	}
	return time.Unix(end, 0).UTC()
}

// Session is the part of a Checkout Session billing reads.
type Session struct {
	ID                string            `json:"id"`
	URL               string            `json:"url"`
	Mode              string            `json:"mode"`
	Status            string            `json:"status"`
	Customer          string            `json:"customer"`
	ClientReferenceID string            `json:"client_reference_id"`
	Metadata          map[string]string `json:"metadata"`
	Subscription      json.RawMessage   `json:"subscription"` // an id, or the object when expanded
}

// SubscriptionID is the session's subscription, expanded or not.
func (s *Session) SubscriptionID() string {
	var id string
	if json.Unmarshal(s.Subscription, &id) == nil {
		return id
	}
	var obj struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(s.Subscription, &obj)
	return obj.ID
}

// CheckoutParams is one upgrade.
type CheckoutParams struct {
	OrgID      int64
	Price      string
	Customer   string // reuse the account's Stripe customer when it has one
	Email      string // otherwise prefill the email
	SuccessURL string // must contain {CHECKOUT_SESSION_ID}
	CancelURL  string
}

// Checkout creates a subscription Checkout Session. The organisation is written on the
// session and on the subscription, so every later event says whose it is.
func (c *Client) Checkout(ctx context.Context, p CheckoutParams) (*Session, error) {
	if !c.cfg.Ours(p.Price) {
		return nil, errors.New("billing: not a BookMeet price")
	}
	org := strconv.FormatInt(p.OrgID, 10)
	f := url.Values{}
	f.Set("mode", "subscription")
	f.Set("line_items[0][price]", p.Price)
	f.Set("line_items[0][quantity]", "1")
	f.Set("success_url", p.SuccessURL)
	f.Set("cancel_url", p.CancelURL)
	f.Set("client_reference_id", org)
	f.Set("metadata[app]", "bookmeet")
	f.Set("metadata[org_id]", org)
	f.Set("subscription_data[metadata][app]", "bookmeet")
	f.Set("subscription_data[metadata][org_id]", org)
	if p.Customer != "" {
		f.Set("customer", p.Customer)
	} else if p.Email != "" {
		f.Set("customer_email", p.Email)
	}
	var s Session
	if err := c.do(ctx, http.MethodPost, "/v1/checkout/sessions", f, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ClockedCustomer makes a test clock frozen at now and a customer on it (test mode only).
func (c *Client) ClockedCustomer(ctx context.Context, orgID int64, email string, now time.Time) (string, error) {
	if !c.cfg.TestClocks {
		return "", errors.New("billing: test clocks are off")
	}
	org := strconv.FormatInt(orgID, 10)
	f := url.Values{}
	f.Set("frozen_time", strconv.FormatInt(now.Unix(), 10))
	f.Set("name", "BookMeet account "+org)
	var clock struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/test_helpers/test_clocks", f, &clock); err != nil {
		return "", err
	}
	f = url.Values{}
	f.Set("test_clock", clock.ID)
	f.Set("metadata[app]", "bookmeet")
	f.Set("metadata[org_id]", org)
	if email != "" {
		f.Set("email", email)
	}
	var cus struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/customers", f, &cus); err != nil {
		return "", err
	}
	return cus.ID, nil
}

// GetSession reads a Checkout Session with its subscription.
func (c *Client) GetSession(ctx context.Context, id string) (*Session, *Subscription, error) {
	var s Session
	if err := c.do(ctx, http.MethodGet, "/v1/checkout/sessions/"+url.PathEscape(id)+"?expand[]=subscription", nil, &s); err != nil {
		return nil, nil, err
	}
	var sub *Subscription
	if len(s.Subscription) > 0 && s.Subscription[0] == '{' {
		sub = &Subscription{}
		if err := json.Unmarshal(s.Subscription, sub); err != nil {
			return nil, nil, fmt.Errorf("billing: decode subscription: %w", err)
		}
	}
	return &s, sub, nil
}

// GetSubscription reads one subscription.
func (c *Client) GetSubscription(ctx context.Context, id string) (*Subscription, error) {
	var s Subscription
	if err := c.do(ctx, http.MethodGet, "/v1/subscriptions/"+url.PathEscape(id), nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Portal opens Stripe's billing portal for a customer.
func (c *Client) Portal(ctx context.Context, customer, returnURL string) (string, error) {
	f := url.Values{}
	f.Set("customer", customer)
	f.Set("return_url", returnURL)
	var out struct {
		URL string `json:"url"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/billing_portal/sessions", f, &out); err != nil {
		return "", err
	}
	return out.URL, nil
}

// Verify checks a webhook's signature with the signing secret.
func (c *Client) Verify(payload []byte, sig string, now time.Time) (*stripe.Event, error) {
	if c.cfg.WebhookSecret == "" {
		return nil, errors.New("billing: webhook signing secret not set")
	}
	return stripe.ConstructEvent(payload, sig, c.cfg.WebhookSecret, now)
}

func (c *Client) do(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.cfg.SecretKey, "")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("billing: stripe: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return fmt.Errorf("billing: stripe %s %s: %d %s", method, path, resp.StatusCode, e.Error.Message)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("billing: decode: %w", err)
		}
	}
	return nil
}
