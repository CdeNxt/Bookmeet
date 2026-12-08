// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestListBookings_hostOnly locks in strict host-only visibility: a member sees
// only the bookings they are the assigned host of. Even the owner of the event
// type does NOT see a booking routed to another team member (round-robin), and
// does see one routed to themselves.
func TestListBookings_hostOnly(t *testing.T) {
	h, database, key, ownerID := setupWorkspaceWithDB(t)
	database.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES ('u2','u2@example.com','Two','UTC',0)`)
	_, etID := seedEventTypeHTTP(t, h, key) // owned by the setup user (the viewer)

	// One booking hosted by another member, one hosted by the viewer.
	database.Exec(`INSERT INTO bookings (id,event_type_id,host_id,start_at,end_at,status)
		VALUES ('b-other','` + etID + `','u2','2027-07-01T10:00:00Z','2027-07-01T10:30:00Z','confirmed')`)
	database.Exec(`INSERT INTO bookings (id,event_type_id,host_id,start_at,end_at,status)
		VALUES ('b-mine','` + etID + `','` + ownerID + `','2027-07-01T12:00:00Z','2027-07-01T12:30:00Z','confirmed')`)

	req := authReq(http.MethodGet, "/v1/bookings", "", key)
	rec := httptest.NewRecorder()
	h.RequireAuth(h.ListBookings)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list bookings: %d — %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	json.Unmarshal(rec.Body.Bytes(), &resp)

	seen := map[string]bool{}
	for _, it := range resp.Items {
		seen[it.ID] = true
	}
	if !seen["b-mine"] {
		t.Error("the viewer should see the booking they host")
	}
	if seen["b-other"] {
		t.Error("the viewer should NOT see a booking hosted by another member, even on their own event type")
	}
}

// TestListBookings_scopeAllIgnoredForAdminAndOwner: a person's bookings are their own.
// The account's owner and an admin asking for ?scope=all get what any member gets: the
// bookings they host and nobody else's. (Rewritten 2026-12-05: this used to assert that
// an admin saw the whole workspace, labelled by host. The owner decided nobody does.)
func TestListBookings_scopeAllIgnoredForAdminAndOwner(t *testing.T) {
	h, database, key, ownerID := setupWorkspaceWithDB(t) // setup user is the owner (admin)
	const adminKey = "admintestkey"
	database.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES ('u2','u2@example.com','Two','UTC',0)`)
	database.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES ('u-admin','admin@example.com','Admin','UTC',1)`)
	database.Exec(`INSERT INTO api_keys (id,user_id,name,key_hash,created_at) VALUES ('k-admin','u-admin','t',?,'2024-01-01')`, sha256HexForTest(adminKey))
	_, etID := seedEventTypeHTTP(t, h, key)
	database.Exec(`INSERT INTO bookings (id,event_type_id,host_id,start_at,end_at,status)
		VALUES ('b-other','` + etID + `','u2','2027-07-01T10:00:00Z','2027-07-01T10:30:00Z','confirmed')`)
	database.Exec(`INSERT INTO bookings (id,event_type_id,host_id,start_at,end_at,status)
		VALUES ('b-mine','` + etID + `','` + ownerID + `','2027-07-01T12:00:00Z','2027-07-01T12:30:00Z','confirmed')`)
	database.Exec(`INSERT INTO bookings (id,event_type_id,host_id,start_at,end_at,status)
		VALUES ('b-admins','` + etID + `','u-admin','2027-07-01T14:00:00Z','2027-07-01T14:30:00Z','confirmed')`)

	for _, c := range []struct{ who, key, own string }{
		{"the account's owner", key, "b-mine"},
		{"an admin", adminKey, "b-admins"},
	} {
		for _, q := range []string{"?scope=all", "?scope=all&show=upcoming,past,cancelled", "?scope=all&host=u2", "?host=u2", ""} {
			got := listBookings(t, h, c.key, q)
			for _, it := range got.Items {
				if it.ID != c.own {
					t.Errorf("%s, GET /v1/bookings%s: saw %s, a booking they do not host", c.who, q, it.ID)
				}
			}
			if q != "?scope=all&host=u2" && q != "?host=u2" && len(got.Items) != 1 {
				t.Errorf("%s, GET /v1/bookings%s: %d bookings; want their own one", c.who, q, len(got.Items))
			}
		}
	}

	// Nothing names another person's booking as theirs to read: no host name is sent.
	req := authReq(http.MethodGet, "/v1/bookings?scope=all", "", key)
	rec := httptest.NewRecorder()
	h.RequireAuth(h.ListBookings)(rec, req)
	if body := rec.Body.String(); strings.Contains(body, "host_name") || strings.Contains(body, "b-other") {
		t.Errorf("the owner's list carries another member's booking or a host name: %s", body)
	}
}

// TestListBookings_nonAdminScopeIgnored: ?scope=all from a non-admin is ignored —
// they still see only their own hosted bookings (no visibility escalation).
func TestListBookings_nonAdminScopeIgnored(t *testing.T) {
	h, database, key, ownerID := setupWorkspaceWithDB(t)
	const memberKey = "membertestkey"
	database.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES ('u2','u2@example.com','Two','UTC',0)`)
	database.Exec(`INSERT INTO api_keys (id,user_id,name,key_hash,created_at) VALUES ('k2','u2','t',?,'2024-01-01')`, sha256HexForTest(memberKey))
	_, etID := seedEventTypeHTTP(t, h, key)
	database.Exec(`INSERT INTO bookings (id,event_type_id,host_id,start_at,end_at,status)
		VALUES ('b-other','` + etID + `','u2','2027-07-01T10:00:00Z','2027-07-01T10:30:00Z','confirmed')`)
	database.Exec(`INSERT INTO bookings (id,event_type_id,host_id,start_at,end_at,status)
		VALUES ('b-mine','` + etID + `','` + ownerID + `','2027-07-01T12:00:00Z','2027-07-01T12:30:00Z','confirmed')`)

	req := authReq(http.MethodGet, "/v1/bookings?scope=all", "", memberKey)
	rec := httptest.NewRecorder()
	h.RequireAuth(h.ListBookings)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list bookings: %d — %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	json.Unmarshal(rec.Body.Bytes(), &resp)

	seen := map[string]bool{}
	for _, it := range resp.Items {
		seen[it.ID] = true
	}
	if !seen["b-other"] {
		t.Error("the member should see their own hosted booking")
	}
	if seen["b-mine"] {
		t.Error("scope=all must be ignored for non-admins — they must not see others' bookings")
	}
}
