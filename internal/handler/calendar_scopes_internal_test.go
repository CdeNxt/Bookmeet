package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/gcal"
	"github.com/calnode/calnode/internal/uid"
)

// Connecting Google Calendar end to end through the handlers, with Google's token endpoint
// faked: the connect asks for the narrow Calendar permissions (J, 2026-12-10), an unticked
// one connects nothing and sends the person to a "connect again" message, and a full grant
// connects the account under its sign-in address.
func TestCalendarConnect_narrowPermissionsAndUntickedOnes(t *testing.T) {
	f := newGmailFixture(t)
	rec := f.do(f.h.ConnectCalendar, http.MethodGet, "/v1/calendar/connect", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	to, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := to.Query().Get("scope"), strings.Join(gcal.CalendarScopes, " ")+" openid email"; got != want {
		t.Fatalf("scopes asked for: %q; want %q", got, want)
	}
	if strings.Contains(" "+to.Query().Get("scope")+" ", " https://www.googleapis.com/auth/calendar ") {
		t.Fatal("still asks for full Calendar access")
	}

	session := uid.New()
	if _, err := f.h.db.Exec(`INSERT INTO sessions (id, user_id, expires_at) VALUES (?, ?, ?)`,
		session, f.userID, time.Now().Add(time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	state := to.Query().Get("state")
	callback := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/calendar/callback?code=x&state="+url.QueryEscape(state), nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
		rec := httptest.NewRecorder()
		f.h.CalendarCallback(rec, req)
		return rec
	}
	connections := func() int {
		var n int
		_ = f.h.db.QueryRow(`SELECT COUNT(*) FROM calendar_connections WHERE user_id = ? AND provider = 'google'`, f.userID).Scan(&n)
		return n
	}
	setScope := func(s string) {
		f.google.mu.Lock()
		f.google.scope = s
		f.google.mu.Unlock()
	}

	// Free/busy unticked on Google's page.
	setScope(gcal.CalendarScopes[0] + " " + gcal.CalendarScopes[2] + " openid email")
	if rec := callback(); rec.Code != http.StatusFound || !strings.HasSuffix(rec.Header().Get("Location"), "/admin/calendar?connected=not_allowed") {
		t.Errorf("callback with a permission unticked: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if n := connections(); n != 0 {
		t.Fatalf("connected with a permission unticked: %d connections", n)
	}

	setScope(strings.Join(gcal.CalendarScopes, " ") + " openid email")
	if rec := callback(); rec.Code != http.StatusFound || !strings.HasSuffix(rec.Header().Get("Location"), "/admin/calendar?connected=true") {
		t.Errorf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	var email string
	_ = f.h.db.QueryRow(`SELECT account_email FROM calendar_connections WHERE user_id = ? AND provider = 'google'`, f.userID).Scan(&email)
	if email != gmailOwnerAddress {
		t.Fatalf("connected account = %q; want %q, from the sign-in address", email, gmailOwnerAddress)
	}
}
