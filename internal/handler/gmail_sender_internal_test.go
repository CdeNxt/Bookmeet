package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/calendar"
	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/featureflag"
	"github.com/calnode/calnode/internal/gcal"
	"github.com/calnode/calnode/internal/uid"
)

const (
	gmailOwnerAddress = "owner.own@gmail.example"
	gmailGuest        = "guest@booker.example"
	gmailTestKey      = "0000000000000000000000000000000000000000000000000000000000000001"
)

// fakeGoogle stands in for Google's token endpoint and Gmail's send API.
type fakeGoogle struct {
	srv        *httptest.Server
	mu         sync.Mutex
	scope      string // what the person allowed on Google's page
	sendStatus int    // what Gmail answers a send with
	sent       []string
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	g := &fakeGoogle{scope: gcal.GmailSendScope + " openid email", sendStatus: http.StatusOK}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		claims, _ := json.Marshal(map[string]string{"email": gmailOwnerAddress})
		g.mu.Lock()
		scope := g.scope
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access", "refresh_token": "refresh", "token_type": "Bearer", "expires_in": 3600,
			"scope": scope, "id_token": "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s",
		})
	})
	mux.HandleFunc("POST /gmail/users/me/messages/send", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Raw string `json:"raw"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		raw, _ := base64.URLEncoding.DecodeString(body.Raw)
		g.mu.Lock()
		status := g.sendStatus
		if status == http.StatusOK {
			g.sent = append(g.sent, string(raw))
		}
		g.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGoogle) messages() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.sent...)
}

func (g *fakeGoogle) set(status int) {
	g.mu.Lock()
	g.sendStatus = status
	g.mu.Unlock()
}

type gmailFixture struct {
	h      *Handler
	mail   *captureMailer
	google *fakeGoogle
	client *gcal.Client
	apiKey string
	userID string
}

func newGmailFixture(t *testing.T) *gmailFixture {
	t.Helper()
	database, err := db.Open("sqlite://:memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	h := New(database, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f := &gmailFixture{h: h, mail: &captureMailer{}, google: newFakeGoogle(t)}
	h.SetMailer(f.mail, "https://book.team.example")
	gc, err := gcal.New(database, "client-id", "client-secret", "https://book.team.example/v1/calendar/callback", gmailTestKey)
	if err != nil {
		t.Fatal(err)
	}
	gc.SetGmailEndpointsForTest(f.google.srv.URL+"/token", f.google.srv.URL+"/gmail")
	f.client = gc
	svc := calendar.NewService(database)
	svc.Register(gc)
	h.SetCalendar(svc)
	// The feature starts off for everyone, the owner included: switch it on.
	h.SetAccountFlags(func(context.Context, featureflag.Key) bool { return true })

	rec := httptest.NewRecorder()
	h.Setup(rec, httptest.NewRequest(http.MethodPost, "/v1/setup",
		strings.NewReader(`{"name":"Olive Owner","email":"olive@host.example","timezone":"UTC"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	var setup struct {
		APIKey string `json:"api_key"`
		UserID string `json:"user_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setup)
	f.apiKey, f.userID = setup.APIKey, setup.UserID
	for day := 0; day < 7; day++ {
		if rec := f.do(h.CreateAvailabilityRule, http.MethodPost, "/v1/availability-rules",
			fmt.Sprintf(`{"day_of_week":%d,"start_time":"00:00","end_time":"23:59"}`, day)); rec.Code != http.StatusCreated {
			t.Fatalf("availability: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := f.do(h.CreateEventType, http.MethodPost, "/v1/event-types",
		`{"slug":"intro","name":"Intro","duration_minutes":30,"location_type":"phone","location_value":"+31 20 000 0000","max_active_bookings":0,"max_future_days":0}`); rec.Code != http.StatusCreated {
		t.Fatalf("event type: %d %s", rec.Code, rec.Body)
	}
	return f
}

func (f *gmailFixture) do(fn http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", f.apiKey)
	rec := httptest.NewRecorder()
	f.h.RequireAuth(fn)(rec, req)
	return rec
}

// connect gives the owner a connected Gmail, as Google's page would.
func (f *gmailFixture) connect(t *testing.T) {
	t.Helper()
	if _, err := f.client.GmailExchange(context.Background(), f.userID, "code"); err != nil {
		t.Fatalf("connect Gmail: %v", err)
	}
}

func (f *gmailFixture) status(t *testing.T) map[string]any {
	t.Helper()
	rec := f.do(f.h.GmailStatus, http.MethodGet, "/v1/gmail/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

var gmailSlot = 0

// book makes a booking as a guest and returns its id.
func (f *gmailFixture) book(t *testing.T) string {
	t.Helper()
	gmailSlot++
	start := time.Now().UTC().Add(72 * time.Hour).Truncate(24 * time.Hour).Add(time.Duration(gmailSlot) * time.Hour)
	req := httptest.NewRequest(http.MethodPost, "/v1/bookings", strings.NewReader(fmt.Sprintf(
		`{"event_type_slug":"intro","start_at":%q,"name":"Guest","email":%q,"timezone":"UTC"}`, start.Format(time.RFC3339), gmailGuest)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.h.CreateBooking(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("book: %d %s", rec.Code, rec.Body)
	}
	var b struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.ID
}

// eventually waits for cond, which background sends make true.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// toGuest counts the messages the organisation's ordinary mailer sent the guest.
func (f *gmailFixture) toGuest() int {
	n := 0
	for _, to := range f.mail.recipients() {
		if to == gmailGuest {
			n++
		}
	}
	return n
}

// With a Gmail connected, the guest's confirmation and cancellation go out from the
// owner's address through Gmail, and not through the organisation's mailer. The host's own
// notification still does.
func TestGmailSender_guestEmailsGoFromTheOwnersGmail(t *testing.T) {
	f := newGmailFixture(t)
	f.connect(t)
	if s := f.status(t); s["available"] != true || s["connected"] != true || s["email"] != gmailOwnerAddress {
		t.Fatalf("status after connecting: %v", s)
	}
	id := f.book(t)
	eventually(t, "the confirmation through Gmail", func() bool { return len(f.google.messages()) == 1 })
	msg := f.google.messages()[0]
	if !strings.Contains(msg, "From: \"Olive Owner\" <"+gmailOwnerAddress+">") || !strings.Contains(msg, "To: <"+gmailGuest+">") {
		t.Errorf("the confirmation is not from the owner's Gmail to the guest:\n%.600s", msg)
	}
	eventually(t, "the host's notification through the ordinary mailer", func() bool { return f.mail.find("olive@host.example") != nil })
	if n := f.toGuest(); n != 0 {
		t.Errorf("the guest was also emailed %d times by the organisation's mailer", n)
	}

	req := httptest.NewRequest(http.MethodDelete, "/v1/bookings/"+id, strings.NewReader(`{}`))
	req.Header.Set("X-API-Key", f.apiKey)
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	f.h.RequireAuth(f.h.CancelBooking)(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	eventually(t, "the cancellation through Gmail", func() bool { return len(f.google.messages()) == 2 })
	if n := f.toGuest(); n != 0 {
		t.Errorf("the cancellation also went through the organisation's mailer")
	}
}

// When Gmail refuses or fails, the email goes from the organisation's mailer instead, and
// the owner is told to reconnect when the permission has ended.
func TestGmailSender_failureFallsBack(t *testing.T) {
	f := newGmailFixture(t)
	f.connect(t)
	f.google.set(http.StatusInternalServerError)
	f.book(t)
	eventually(t, "the confirmation from the ordinary mailer", func() bool { return f.toGuest() == 1 })
	if s := f.status(t); s["connected"] != true || s["needs_reconnect"] != false {
		t.Errorf("after a passing failure: %v", s)
	}
	f.google.set(http.StatusUnauthorized)
	f.book(t)
	eventually(t, "the second confirmation from the ordinary mailer", func() bool { return f.toGuest() == 2 })
	eventually(t, "the reconnect note", func() bool { return f.status(t)["needs_reconnect"] == true })
	if len(f.google.messages()) != 0 {
		t.Errorf("Gmail sent something it refused")
	}
	// A send that works again clears the note.
	f.google.set(http.StatusOK)
	f.book(t)
	eventually(t, "a send through Gmail again", func() bool { return len(f.google.messages()) == 1 })
	eventually(t, "the note cleared", func() bool { return f.status(t)["needs_reconnect"] == false })
}

// Disconnected, or with the feature switched off, everything goes from the organisation's
// mailer, and a connection that exists is not used.
func TestGmailSender_disconnectedOrSwitchedOff(t *testing.T) {
	f := newGmailFixture(t)
	// As it ships: off for the owner too, until someone switches it on.
	f.h.SetAccountFlags(nil)
	if s := f.status(t); s["available"] != false {
		t.Fatalf("the feature is on before anyone switched it on: %v", s)
	}
	f.h.SetAccountFlags(func(context.Context, featureflag.Key) bool { return true })
	f.connect(t)
	if rec := f.do(f.h.DisconnectGmail, http.MethodDelete, "/v1/gmail/connection", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("disconnect: %d %s", rec.Code, rec.Body)
	}
	if s := f.status(t); s["connected"] != false {
		t.Fatalf("status after disconnecting: %v", s)
	}
	f.book(t)
	eventually(t, "the confirmation from the ordinary mailer", func() bool { return f.toGuest() == 1 })

	f.connect(t)
	f.h.SetAccountFlags(func(context.Context, featureflag.Key) bool { return false })
	if s := f.status(t); s["available"] != false || s["connected"] != false {
		t.Errorf("status with the feature off: %v", s)
	}
	if rec := f.do(f.h.ConnectGmail, http.MethodGet, "/v1/gmail/connect", ""); rec.Code != http.StatusNotFound {
		t.Errorf("connect with the feature off: %d", rec.Code)
	}
	f.book(t)
	eventually(t, "the second confirmation from the ordinary mailer", func() bool { return f.toGuest() == 2 })
	if n := len(f.google.messages()); n != 0 {
		t.Errorf("Gmail was used %d times while disconnected or switched off", n)
	}
}

// Google is asked for the send-only permission and nothing else of Gmail's, and the
// consent finishes only in the browser of the person who started it.
func TestGmailSender_connectAsksOnlyToSend(t *testing.T) {
	f := newGmailFixture(t)
	rec := f.do(f.h.ConnectGmail, http.MethodGet, "/v1/gmail/connect", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	to, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got := to.Query().Get("scope"); got != gcal.GmailSendScope+" openid email" {
		t.Errorf("scopes asked for: %q", got)
	}
	state := to.Query().Get("state")
	callback := func(cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/calendar/callback?code=x&state="+url.QueryEscape(state), nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie})
		}
		rec := httptest.NewRecorder()
		f.h.CalendarCallback(rec, req)
		return rec
	}
	if rec := callback(""); rec.Code != http.StatusForbidden {
		t.Errorf("callback in a browser that is not signed in: %d", rec.Code)
	}
	if s, _ := f.client.GmailSenderOf(context.Background(), f.userID); s != nil {
		t.Fatal("a callback outside the owner's browser connected a Gmail")
	}
	session := uid.New()
	if _, err := f.h.db.Exec(`INSERT INTO sessions (id, user_id, expires_at) VALUES (?, ?, ?)`,
		session, f.userID, time.Now().Add(time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	// The person unticked sending on Google's page: nothing is connected.
	f.google.mu.Lock()
	f.google.scope = "openid email"
	f.google.mu.Unlock()
	if rec := callback(session); rec.Code != http.StatusFound || !strings.HasSuffix(rec.Header().Get("Location"), "gmail=not_allowed") {
		t.Errorf("callback without the permission: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if s, _ := f.client.GmailSenderOf(context.Background(), f.userID); s != nil {
		t.Fatal("connected without the send permission")
	}
	f.google.mu.Lock()
	f.google.scope = gcal.GmailSendScope + " openid email"
	f.google.mu.Unlock()
	if rec := callback(session); rec.Code != http.StatusFound || !strings.HasSuffix(rec.Header().Get("Location"), "gmail=connected") {
		t.Errorf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if s, _ := f.client.GmailSenderOf(context.Background(), f.userID); s == nil || s.Email != gmailOwnerAddress {
		t.Fatalf("after the callback: %+v", s)
	}
	// The token is stored encrypted.
	var enc string
	_ = f.h.db.QueryRow(`SELECT refresh_token_enc FROM gmail_senders WHERE user_id = ?`, f.userID).Scan(&enc)
	if enc == "" || strings.Contains(enc, "refresh") {
		t.Errorf("the token is not stored encrypted")
	}
}

// One person's connected Gmail is theirs: another member neither sees it nor sends by it.
func TestGmailSender_belongsToOneUser(t *testing.T) {
	f := newGmailFixture(t)
	f.connect(t)
	other := uid.New()
	if _, err := f.h.db.Exec(`INSERT INTO users (id, name, email) VALUES (?, 'Other Member', 'other@host.example')`, other); err != nil {
		t.Fatal(err)
	}
	f.h.SetAccountFlags(func(context.Context, featureflag.Key) bool { return true })
	if s, err := f.client.GmailSenderOf(context.Background(), other); err != nil || s != nil {
		t.Fatalf("another member sees a Gmail: %+v %v", s, err)
	}
	if m := f.h.guestMailer(context.Background(), other); m != f.h.mailer {
		t.Error("another member's guests would be emailed from the first member's Gmail")
	}
	if err := f.client.GmailSend(context.Background(), other, []byte("x")); err == nil {
		t.Error("another member could send through the first member's Gmail")
	}
	if err := f.client.GmailDisconnect(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.client.GmailSenderOf(context.Background(), f.userID); s == nil {
		t.Error("another member's disconnect removed the first member's Gmail")
	}
}
