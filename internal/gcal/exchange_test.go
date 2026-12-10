package gcal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The calendar connection asks Google for three narrow permissions, not full Calendar access,
// and learns the account's address from the sign-in email rather than from calendars.get
// (which none of the three permits). J, 2026-12-10.

const allCalendarScopes = "https://www.googleapis.com/auth/calendar.events https://www.googleapis.com/auth/calendar.freebusy https://www.googleapis.com/auth/calendar.calendarlist.readonly openid https://www.googleapis.com/auth/userinfo.email"

// fakeTokenServer answers the code exchange with the given granted scopes and, when email is
// set, an ID token naming it. Any other request (a Calendar API call) fails the test.
func fakeTokenServer(t *testing.T, scope, email string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/token" {
			t.Errorf("unexpected call to Google during connect: %s %s", r.Method, r.URL.Path)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		body := map[string]any{
			"access_token": "access", "refresh_token": "refresh", "token_type": "Bearer", "expires_in": 3600,
			"scope": scope,
		}
		if email != "" {
			claims, _ := json.Marshal(map[string]string{"email": email})
			body["id_token"] = "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func exchangeClient(t *testing.T, scope, email string) *Client {
	t.Helper()
	c := newTestClient(t)
	seedUser(t, c.db, "user-1")
	srv := fakeTokenServer(t, scope, email)
	c.config.Endpoint.TokenURL = srv.URL + "/token"
	c.apiBase = srv.URL // a Calendar API call during connect would land here and fail
	return c
}

func connectionEmails(t *testing.T, c *Client) []string {
	t.Helper()
	rows, err := c.db.Query(`SELECT COALESCE(account_email,'') FROM calendar_connections WHERE user_id = 'user-1' AND provider = 'google'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func TestAuthURL_asksForTheNarrowCalendarPermissionsOnly(t *testing.T) {
	u, err := url.Parse(newTestClient(t).AuthURL("s"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(u.Query().Get("scope"))
	want := []string{
		"https://www.googleapis.com/auth/calendar.events",
		"https://www.googleapis.com/auth/calendar.freebusy",
		"https://www.googleapis.com/auth/calendar.calendarlist.readonly",
		"openid", "email",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("scope = %q; want %q", got, want)
	}
	for _, s := range got {
		if s == "https://www.googleapis.com/auth/calendar" {
			t.Fatal("still asks for full Calendar access")
		}
	}
}

func TestExchange_freshConnectionSavesTheSignInAddress(t *testing.T) {
	c := exchangeClient(t, allCalendarScopes, "Host@Example.com")
	if err := c.Exchange(context.Background(), "user-1", "code", ""); err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	if got := connectionEmails(t, c); len(got) != 1 || got[0] != "host@example.com" {
		t.Fatalf("connections = %q; want one, for host@example.com", got)
	}
}

// A second Google account gets its own row, and reconnecting the first replaces its row:
// what the address lookup is for.
func TestExchange_twoAccountsStaySeparate(t *testing.T) {
	c := exchangeClient(t, allCalendarScopes, "first@example.com")
	ctx := context.Background()
	if err := c.Exchange(ctx, "user-1", "code", ""); err != nil {
		t.Fatal(err)
	}
	c.config.Endpoint.TokenURL = fakeTokenServer(t, allCalendarScopes, "second@example.com").URL + "/token"
	if err := c.Exchange(ctx, "user-1", "code", ""); err != nil {
		t.Fatal(err)
	}
	c.config.Endpoint.TokenURL = fakeTokenServer(t, allCalendarScopes, "first@example.com").URL + "/token"
	if err := c.Exchange(ctx, "user-1", "code", ""); err != nil {
		t.Fatal(err)
	}
	got := connectionEmails(t, c)
	if len(got) != 2 {
		t.Fatalf("connections = %q; want first and second, once each", got)
	}
}

func TestExchange_untickedPermissionSavesNothing(t *testing.T) {
	for name, scope := range map[string]string{
		"no events":            strings.Replace(allCalendarScopes, "https://www.googleapis.com/auth/calendar.events ", "", 1),
		"no free/busy":         strings.Replace(allCalendarScopes, "https://www.googleapis.com/auth/calendar.freebusy ", "", 1),
		"no calendar list":     strings.Replace(allCalendarScopes, "https://www.googleapis.com/auth/calendar.calendarlist.readonly ", "", 1),
		"sign-in only":         "openid https://www.googleapis.com/auth/userinfo.email",
		"old full access only": "https://www.googleapis.com/auth/calendar openid https://www.googleapis.com/auth/userinfo.email",
	} {
		t.Run(name, func(t *testing.T) {
			c := exchangeClient(t, scope, "host@example.com")
			err := c.Exchange(context.Background(), "user-1", "code", "")
			if !errors.Is(err, ErrCalendarNotGranted) {
				t.Fatalf("Exchange = %v; want ErrCalendarNotGranted", err)
			}
			if got := connectionEmails(t, c); len(got) != 0 {
				t.Fatalf("connections = %q; want none saved", got)
			}
		})
	}
}

func TestExchange_noAddressSavesNothing(t *testing.T) {
	c := exchangeClient(t, allCalendarScopes, "")
	if err := c.Exchange(context.Background(), "user-1", "code", ""); err == nil || errors.Is(err, ErrCalendarNotGranted) {
		t.Fatalf("Exchange = %v; want an error saying Google did not name the account", err)
	}
	if got := connectionEmails(t, c); len(got) != 0 {
		t.Fatalf("connections = %q; want none saved", got)
	}
}
