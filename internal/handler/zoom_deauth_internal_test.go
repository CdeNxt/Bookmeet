package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/zoom"
)

const zoomTestSecretToken = "zoom-test-secret-token"

// zoomNotice builds a call as Zoom sends it, signed with token at time at.
func zoomNotice(body, token string, at time.Time) *http.Request {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("v0:" + ts + ":" + body))
	r := httptest.NewRequest(http.MethodPost, "/v1/zoom/deauthorized", strings.NewReader(body))
	r.Header.Set("x-zm-request-timestamp", ts)
	r.Header.Set("x-zm-signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
	return r
}

func zoomDeauthFixture(t *testing.T) *ownerFixture {
	t.Helper()
	f := newOwnerFixture(t)
	zc, err := zoom.New(f.h.db, "client", "secret", "http://localhost/zoom/callback", strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	f.h.SetZoom(zc)
	f.h.SetZoomSecretToken(zoomTestSecretToken)
	if _, err := f.h.db.Exec(`INSERT INTO zoom_connections (user_id, access_token_enc, zoom_user_id) VALUES (?, 'x', 'zoom-user-1')`, f.userID); err != nil {
		t.Fatal(err)
	}
	return f
}

func zoomConnections(t *testing.T, f *ownerFixture) int {
	t.Helper()
	var n int
	if err := f.h.db.QueryRow(`SELECT COUNT(*) FROM zoom_connections`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const zoomDeauthBody = `{"event":"app_deauthorized","payload":{"user_id":"zoom-user-1","account_id":"acct","client_id":"client"}}`

// Spec E3: when a person removes the app on Zoom's side, Zoom tells BookMeet and their
// Zoom connection is deleted. Their meeting types stay.
func TestZoomDeauthorized_removesThatZoomUsersConnection(t *testing.T) {
	f := zoomDeauthFixture(t)
	if _, err := f.h.db.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES ('u-other','other@example.com','Other','UTC',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.db.Exec(`INSERT INTO zoom_connections (user_id, access_token_enc, zoom_user_id) VALUES ('u-other', 'x', 'zoom-user-2')`); err != nil {
		t.Fatal(err)
	}
	var typesBefore int
	_ = f.h.db.QueryRow(`SELECT COUNT(*) FROM event_types`).Scan(&typesBefore)

	rec := httptest.NewRecorder()
	f.h.ZoomDeauthorized(rec, zoomNotice(zoomDeauthBody, zoomTestSecretToken, time.Now()))
	if rec.Code != http.StatusOK {
		t.Fatalf("signed notice: %d %s", rec.Code, rec.Body)
	}
	var left string
	if err := f.h.db.QueryRow(`SELECT zoom_user_id FROM zoom_connections`).Scan(&left); err != nil || left != "zoom-user-2" {
		t.Fatalf("after the notice the connections left are %q (%v); want only zoom-user-2's", left, err)
	}
	var typesAfter int
	_ = f.h.db.QueryRow(`SELECT COUNT(*) FROM event_types`).Scan(&typesAfter)
	if typesAfter != typesBefore {
		t.Errorf("meeting types went from %d to %d; a Zoom removal deletes only the connection", typesBefore, typesAfter)
	}
}

// Nobody but Zoom can delete a connection through this public address.
func TestZoomDeauthorized_refusesWhatZoomDidNotSign(t *testing.T) {
	f := zoomDeauthFixture(t)
	cases := map[string]*http.Request{
		"signed with another secret": zoomNotice(zoomDeauthBody, "someone-elses-token", time.Now()),
		"an old, replayed notice":    zoomNotice(zoomDeauthBody, zoomTestSecretToken, time.Now().Add(-time.Hour)),
		"no signature":               httptest.NewRequest(http.MethodPost, "/v1/zoom/deauthorized", strings.NewReader(zoomDeauthBody)),
	}
	tampered := zoomNotice(zoomDeauthBody, zoomTestSecretToken, time.Now())
	tampered.Body = http.NoBody
	cases["a signature for a different body"] = tampered
	for name, req := range cases {
		rec := httptest.NewRecorder()
		f.h.ZoomDeauthorized(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d; want 401", name, rec.Code)
		}
	}
	if n := zoomConnections(t, f); n != 1 {
		t.Fatalf("a refused notice removed a connection: %d left", n)
	}

	// With no Secret Token on the server the address does not exist.
	f.h.SetZoomSecretToken("")
	rec := httptest.NewRecorder()
	f.h.ZoomDeauthorized(rec, zoomNotice(zoomDeauthBody, "", time.Now()))
	if rec.Code != http.StatusNotFound {
		t.Errorf("no Secret Token set: %d; want 404", rec.Code)
	}
	if n := zoomConnections(t, f); n != 1 {
		t.Fatalf("connection removed with no Secret Token set: %d left", n)
	}
}

// Zoom checks the address before accepting it: it sends a token and expects it back with
// its HMAC under the app's Secret Token.
func TestZoomDeauthorized_answersZoomsAddressCheck(t *testing.T) {
	f := zoomDeauthFixture(t)
	rec := httptest.NewRecorder()
	f.h.ZoomDeauthorized(rec, zoomNotice(`{"event":"endpoint.url_validation","payload":{"plainToken":"abc123"}}`, zoomTestSecretToken, time.Now()))
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("address check: %d %s", rec.Code, rec.Body)
	}
	mac := hmac.New(sha256.New, []byte(zoomTestSecretToken))
	mac.Write([]byte("abc123"))
	if out["plainToken"] != "abc123" || out["encryptedToken"] != hex.EncodeToString(mac.Sum(nil)) {
		t.Errorf("address check answered %v", out)
	}
	if n := zoomConnections(t, f); n != 1 {
		t.Fatalf("the address check removed a connection")
	}
}
