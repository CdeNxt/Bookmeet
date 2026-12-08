// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package zoom

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/secret"
)

const testKeyHex = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open("sqlite://:memory:")
	if err != nil {
		t.Fatalf("newTestDB: open: %v", err)
	}
	if err := db.Migrate(database); err != nil {
		t.Fatalf("newTestDB: migrate: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func newTestClient(t *testing.T) *Client {
	t.Helper()
	c, err := New(newTestDB(t), "client-id", "client-secret", "http://localhost/callback", testKeyHex)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func seedUser(t *testing.T, database *sql.DB, userID string) {
	t.Helper()
	_, err := database.ExecContext(context.Background(), `
		INSERT INTO users (id, email, name, iana_timezone, is_admin, created_at)
		VALUES (?, ?, 'Test Host', 'UTC', 0, '2026-01-01T00:00:00Z')`,
		userID, userID+"@test.example")
	if err != nil {
		t.Fatalf("seedUser(%q): %v", userID, err)
	}
}

// connectZoom inserts a non-expired Zoom token row for userID.
func connectZoom(t *testing.T, database *sql.DB, userID, accessToken string) {
	t.Helper()
	key, _ := secret.ParseKey(testKeyHex)
	enc, err := secret.Encrypt(key, accessToken)
	if err != nil {
		t.Fatalf("encrypt token: %v", err)
	}
	_, err = database.ExecContext(context.Background(), `
		INSERT INTO zoom_connections (user_id, access_token_enc, refresh_token_enc, expiry_at, created_at)
		VALUES (?, ?, '', ?, ?)`,
		userID, enc,
		time.Now().Add(time.Hour).Format(time.RFC3339),
		time.Now().Format(time.RFC3339))
	if err != nil {
		t.Fatalf("connectZoom: %v", err)
	}
}

func TestCreateMeeting(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"id":83746522,"join_url":"https://zoom.us/j/83746522"}`)
	}))
	defer srv.Close()

	c := newTestClient(t)
	c.apiBase = srv.URL
	seedUser(t, c.db, "host-1")
	connectZoom(t, c.db, "host-1", "access-tok")

	join, mid, err := c.CreateMeeting(context.Background(), "host-1", MeetingParams{
		Topic:           "Intro with Alex",
		Start:           time.Date(2026, 6, 25, 21, 0, 0, 0, time.UTC),
		DurationMinutes: 30,
		Timezone:        "Pacific/Auckland",
	})
	if err != nil {
		t.Fatalf("CreateMeeting: %v", err)
	}
	if join != "https://zoom.us/j/83746522" {
		t.Errorf("join_url = %q", join)
	}
	if mid != "83746522" { // numeric id stringified
		t.Errorf("meeting id = %q; want 83746522", mid)
	}
	if gotMethod != http.MethodPost || gotPath != "/users/me/meetings" {
		t.Errorf("request = %s %s; want POST /users/me/meetings", gotMethod, gotPath)
	}
	if gotAuth != "Bearer access-tok" {
		t.Errorf("auth = %q; want Bearer access-tok", gotAuth)
	}
	if gotBody["start_time"] != "2026-06-25T21:00:00Z" {
		t.Errorf("start_time = %v; want 2026-06-25T21:00:00Z", gotBody["start_time"])
	}
	if d, _ := gotBody["duration"].(float64); d != 30 {
		t.Errorf("duration = %v; want 30", gotBody["duration"])
	}
}

func TestCreateMeeting_notConnected(t *testing.T) {
	c := newTestClient(t)
	seedUser(t, c.db, "host-2")
	if _, _, err := c.CreateMeeting(context.Background(), "host-2", MeetingParams{Topic: "x", DurationMinutes: 30}); err == nil {
		t.Error("expected an error when the host has no Zoom connection")
	}
}

func TestDeleteMeeting_idempotentOn404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound) // already gone
	}))
	defer srv.Close()
	c := newTestClient(t)
	c.apiBase = srv.URL
	seedUser(t, c.db, "host-3")
	connectZoom(t, c.db, "host-3", "tok")
	if err := c.DeleteMeeting(context.Background(), "host-3", "999"); err != nil {
		t.Errorf("DeleteMeeting should treat 404 as success, got: %v", err)
	}
}

// Disconnecting tells Zoom to revoke the token with the app's own credentials, and removes
// the connection here whatever Zoom answers.
func TestDisconnect_revokesAtZoomAndRemovesTheConnection(t *testing.T) {
	for _, zoomAnswers := range []int{http.StatusOK, http.StatusInternalServerError} {
		c := newTestClient(t)
		seedUser(t, c.db, "u1")
		connectZoom(t, c.db, "u1", "live-access-token")
		var gotToken, gotUser string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			gotToken = r.PostForm.Get("token")
			gotUser, _, _ = r.BasicAuth()
			w.WriteHeader(zoomAnswers)
		}))
		c.revokeURL = srv.URL
		if err := c.Disconnect(context.Background(), "u1"); err != nil {
			t.Fatalf("Zoom answering %d: Disconnect: %v", zoomAnswers, err)
		}
		srv.Close()
		if gotToken != "live-access-token" || gotUser != "client-id" {
			t.Errorf("Zoom answering %d: revoke got token %q from app %q", zoomAnswers, gotToken, gotUser)
		}
		if ok, _ := c.Connected(context.Background(), "u1"); ok {
			t.Errorf("Zoom answering %d: still connected after Disconnect", zoomAnswers)
		}
	}
}

// RemoveZoomUser deletes only the connections of the Zoom user it is given, and none when
// the id is empty (a connection made before ids were kept has an empty one).
func TestRemoveZoomUser_onlyThatZoomUser(t *testing.T) {
	c := newTestClient(t)
	for _, u := range []string{"u1", "u2", "u3"} {
		seedUser(t, c.db, u)
		connectZoom(t, c.db, u, "tok-"+u)
	}
	if _, err := c.db.Exec(`UPDATE zoom_connections SET zoom_user_id = 'Z1' WHERE user_id = 'u1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Exec(`UPDATE zoom_connections SET zoom_user_id = 'Z2' WHERE user_id = 'u2'`); err != nil {
		t.Fatal(err)
	}
	if n, err := c.RemoveZoomUser(context.Background(), ""); err != nil || n != 0 {
		t.Fatalf("empty id removed %d (%v); want none", n, err)
	}
	if n, err := c.RemoveZoomUser(context.Background(), "Z1"); err != nil || n != 1 {
		t.Fatalf("Z1 removed %d (%v); want 1", n, err)
	}
	for u, want := range map[string]bool{"u1": false, "u2": true, "u3": true} {
		if ok, _ := c.Connected(context.Background(), u); ok != want {
			t.Errorf("%s connected = %v; want %v", u, ok, want)
		}
	}
}

// Connecting keeps Zoom's id for the person, read from /users/me.
func TestZoomUserID_readFromUsersMe(t *testing.T) {
	c := newTestClient(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/me" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"id":"Zabc","email":"x@example.com"}`)
	}))
	defer srv.Close()
	c.apiBase = srv.URL
	id, err := c.zoomUserID(context.Background(), &oauth2.Token{AccessToken: "tok"})
	if err != nil || id != "Zabc" {
		t.Fatalf("zoomUserID = %q, %v", id, err)
	}
}
