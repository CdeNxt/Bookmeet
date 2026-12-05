package orgs

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/config"
)

const senderAddress = "hello@bookmeet.example"

// withSender starts a world whose server has the BookMeet sender set, delivering to box.
func withSender(t *testing.T) (*world, *mailbox) {
	box := newMailbox(t)
	w := newWorldWith(t, func(c *config.Config) {
		c.SenderAddress, c.SenderName = senderAddress, "BookMeet"
		c.SenderSMTPHost, c.SenderSMTPPort, c.SenderSMTPStartTLS = "127.0.0.1", box.port, false
	})
	return w, box
}

// book makes a booking in the tenant's organisation the way a guest does.
func (w *world) book(tn *tenant, guest string) {
	w.t.Helper()
	from := time.Now().UTC().AddDate(0, 0, 5).Format("2006-01-02")
	rec := w.do("GET", "/v1/event-types/"+tn.slug+"/slots?from="+from+"&to="+from+"&tz=UTC", nil, nil)
	var slots struct {
		Slots []struct {
			Start string `json:"start"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &slots); err != nil || len(slots.Slots) == 0 {
		w.t.Fatalf("%s: slots: %d %s", tn.tag, rec.Code, rec.Body)
	}
	rec = w.do("POST", "/v1/bookings", map[string]any{
		"event_type_slug": tn.slug, "start_at": slots.Slots[len(slots.Slots)-1].Start, "name": "Sender Guest",
		"email": guest, "timezone": "UTC",
	}, nil)
	if rec.Code != http.StatusCreated {
		w.t.Fatalf("%s: book: %d %s", tn.tag, rec.Code, rec.Body)
	}
}

// waitFor returns the first message in the box that mentions the text, or "".
func waitFor(box *mailbox, text string, patience time.Duration) string {
	deadline := time.Now().Add(patience)
	for {
		for _, msg := range box.messages() {
			if strings.Contains(msg, text) {
				return msg
			}
		}
		if time.Now().After(deadline) {
			return ""
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// clearMail blanks an organisation's own mail settings.
func (w *world) clearMail(tn *tenant) {
	w.t.Helper()
	w.call(tn, "PATCH", "/v1/settings/email", map[string]any{"smtp_host": ""})
}

// An organisation with no mail settings of its own sends from the BookMeet sender: at once
// when its settings are blanked, and never from the first organisation's address or server.
func TestSender_blankSettingsSendFromBookMeet(t *testing.T) {
	w, box := withSender(t)
	one, two := w.tenants[1], w.tenants[2]
	if got := w.org(2).handler.MailSource(); got != "own" {
		t.Fatalf("seeded organisation: mail source %q, want own", got)
	}
	w.clearMail(two)
	if got := w.org(2).handler.MailSource(); got != "bookmeet" {
		t.Fatalf("after blanking: mail source %q, want bookmeet", got)
	}
	before := len(one.mail.messages())
	w.book(two, "sender-guest@example.com")

	msg := waitFor(box, "sender-guest@example.com", 15*time.Second)
	if msg == "" {
		t.Fatalf("the confirmation did not reach the BookMeet sender; it has %d messages", len(box.messages()))
	}
	if !strings.Contains(msg, senderAddress) {
		t.Errorf("the confirmation is not from the BookMeet address:\n%.800s", msg)
	}
	for _, m := range box.messages() {
		if strings.Contains(m, "book-"+one.tag+"@example.com") || strings.Contains(m, one.secret) {
			t.Errorf("mail from the BookMeet sender carries the first organisation's address or name:\n%.800s", m)
		}
	}
	w.settle()
	if after := len(one.mail.messages()); after != before {
		t.Errorf("the first organisation's mail server was given %d messages for another organisation", after-before)
	}
	for _, m := range two.mail.messages() {
		if strings.Contains(m, "sender-guest@example.com") {
			t.Error("the organisation's old mail server was still used after its settings were blanked")
		}
	}
}

// A new organisation has no mail settings: it sends from BookMeet from the start, and the
// first organisation keeps its own.
func TestSender_newOrganisationSendsFromBookMeet(t *testing.T) {
	w, box := withSender(t)
	one := w.tenants[1]
	id, err := Create(context.Background(), w.central, &w.cfg, w.secrets, "Charlie",
		Owner{Name: "Charlie Owner", Email: "charlie@example.com", Password: "correct-horse-charlie-1"}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	w.m.Reload(context.Background())
	if got := w.org(id).handler.MailSource(); got != "bookmeet" {
		t.Fatalf("new organisation: mail source %q, want bookmeet", got)
	}
	if got := w.org(1).handler.MailSource(); got != "own" {
		t.Errorf("first organisation: mail source %q, want own", got)
	}
	before := len(one.mail.messages())
	if rec := w.do("POST", "/v1/auth/password/forgot", map[string]any{"email": "charlie@example.com"}, nil); rec.Code >= 300 {
		t.Fatalf("forgot password: %d %s", rec.Code, rec.Body)
	}
	msg := waitFor(box, "charlie@example.com", 15*time.Second)
	if msg == "" {
		t.Fatal("the account email did not reach the BookMeet sender")
	}
	if !strings.Contains(msg, senderAddress) {
		t.Errorf("the account email is not from the BookMeet address:\n%.800s", msg)
	}
	if after := len(one.mail.messages()); after != before {
		t.Errorf("the first organisation's mail server was given another organisation's account email")
	}
}

// Until the sender is set, an organisation without mail settings sends nothing. It never
// borrows the first organisation's settings.
func TestSender_unsetSendsNothing(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	w.clearMail(two)
	if got := w.org(2).handler.MailSource(); got != "none" {
		t.Fatalf("mail source %q, want none", got)
	}
	oneBefore, twoBefore := len(one.mail.messages()), len(two.mail.messages())
	w.book(two, "sender-guest@example.com")
	w.settle()
	time.Sleep(500 * time.Millisecond)
	if n := len(one.mail.messages()); n != oneBefore {
		t.Errorf("the first organisation's mail server sent %d messages for another organisation", n-oneBefore)
	}
	if n := len(two.mail.messages()); n != twoBefore {
		t.Errorf("mail still went out through the blanked settings: %d messages", n-twoBefore)
	}

	// The console says so.
	w.org(1).handler.SetOperator(one.email)
	rec := w.do("GET", "/v1/console/organisations", nil, asSession(one.session))
	var out struct {
		Sender        struct{ Set bool }
		Organisations []struct {
			ID   int64
			Mail string
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("console: %d %s (%v)", rec.Code, rec.Body, err)
	}
	if out.Sender.Set {
		t.Error("console says the BookMeet sender is set")
	}
	for _, o := range out.Organisations {
		if want := map[int64]string{1: "own", 2: "none"}[o.ID]; o.Mail != want {
			t.Errorf("console: organisation %d mail %q, want %q", o.ID, o.Mail, want)
		}
	}
}
