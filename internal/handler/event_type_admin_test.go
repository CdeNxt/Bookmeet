// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package handler_test

import (
	"database/sql"
	"encoding/json"
	"github.com/calnode/calnode/internal/featureflag"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/zoom"
)

// A person's event types are their own (J, 2026-12-05): nobody else in the account lists,
// opens or changes them, an admin and the instance owner included. Upstream Calnode let any
// admin do all three (discussion #155); these tests are that rule turned round. Every
// request goes through RequireAuth with an X-API-Key, so they also check that an admin's
// key carries no more than a member's here.

type etAdminItem struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Owned      bool   `json:"owned"`
	CanEdit    bool   `json:"can_edit"`
	OwnerID    string `json:"owner_id"`
	OwnerName  string `json:"owner_name"`
	OwnerEmail string `json:"owner_email"`
}

// adminWorkspace is a workspace with the instance owner (from /v1/setup), a plain
// admin, an event type owned by a member, and a second member who neither owns nor
// hosts it.
type adminWorkspace struct {
	h                          *handler.Handler
	db                         *sql.DB
	ownerKey, adminKey         string
	memberKey, otherKey        string
	slug, etID                 string
	adminID, memberID, otherID string
}

func setupAdminWorkspace(t *testing.T) adminWorkspace {
	t.Helper()
	h, database, ownerKey, _ := setupWorkspaceWithDB(t)
	ws := adminWorkspace{
		h: h, db: database, ownerKey: ownerKey,
		adminKey: "admin-et-key", memberKey: "member-et-key", otherKey: "other-et-key",
		adminID: "u-admin", memberID: "u-member", otherID: "u-other",
	}
	for _, u := range []struct {
		id, email, name, key string
		admin                int
	}{
		{ws.adminID, "admin@example.com", "Ada Admin", ws.adminKey, 1},
		{ws.memberID, "member@example.com", "Mo Member", ws.memberKey, 0},
		{ws.otherID, "other@example.com", "Otto Other", ws.otherKey, 0},
	} {
		if _, err := database.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES (?,?,?,'UTC',?)`, u.id, u.email, u.name, u.admin); err != nil {
			t.Fatalf("seed user %s: %v", u.id, err)
		}
		if _, err := database.Exec(`INSERT INTO api_keys (id,user_id,name,key_hash,created_at) VALUES (?,?,'t',?,'2024-01-01')`, "k-"+u.id, u.id, sha256HexForTest(u.key)); err != nil {
			t.Fatalf("seed key %s: %v", u.id, err)
		}
	}
	ws.slug, ws.etID = seedEventTypeHTTP(t, h, ws.memberKey)
	return ws
}

func etCall(t *testing.T, h http.HandlerFunc, method, path, slug, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := authReq(method, path, body, key)
	if slug != "" {
		req.SetPathValue("slug", slug)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func listETs(t *testing.T, h *handler.Handler, key, query string) map[string]etAdminItem {
	t.Helper()
	rec := etCall(t, h.RequireAuth(h.ListEventTypes), http.MethodGet, "/v1/event-types"+query, "", "", key)
	if rec.Code != http.StatusOK {
		t.Fatalf("list event types%s: %d — %s", query, rec.Code, rec.Body.String())
	}
	var resp struct {
		Items []etAdminItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("list decode: %v", err)
	}
	out := map[string]etAdminItem{}
	for _, it := range resp.Items {
		out[it.Slug] = it
	}
	return out
}

func TestEventTypes_nobodyListsAnotherPersonsEventTypes(t *testing.T) {
	ws := setupAdminWorkspace(t)

	for name, key := range map[string]string{"admin": ws.adminKey, "instance owner": ws.ownerKey, "another member": ws.otherKey} {
		for _, query := range []string{"", "?scope=all"} {
			if _, ok := listETs(t, ws.h, key, query)[ws.slug]; ok {
				t.Errorf("%s, list%s: sees another person's event type", name, query)
			}
		}
	}
	// The owner's own view is unchanged.
	it, ok := listETs(t, ws.h, ws.memberKey, "")[ws.slug]
	if !ok || !it.Owned || !it.CanEdit || it.OwnerID != ws.memberID {
		t.Errorf("owner list: %+v (present=%v); want owned, editable, owner_id = self", it, ok)
	}
	if it.OwnerName != "" || it.OwnerEmail != "" {
		t.Errorf("owner list: owner_name/email = %q/%q; want empty for the owner's own event type", it.OwnerName, it.OwnerEmail)
	}
}

func TestEventTypes_nobodyOpensOrChangesAnotherPersonsEventType(t *testing.T) {
	ws := setupAdminWorkspace(t)
	h := ws.h
	path := "/v1/event-types/" + ws.slug

	for who, key := range map[string]string{"admin": ws.adminKey, "instance owner": ws.ownerKey, "another member": ws.otherKey} {
		for _, c := range []struct {
			name         string
			fn           http.HandlerFunc
			method, path string
			body         string
		}{
			{"get", h.GetEventType, http.MethodGet, path, ""},
			{"patch", h.PatchEventType, http.MethodPatch, path, `{"name":"Hijacked"}`},
			{"take off the booking page", h.PatchEventType, http.MethodPatch, path, `{"is_public":false}`},
			{"archive", h.PatchEventType, http.MethodPatch, path, `{"archived":true}`},
			{"delete", h.DeleteEventType, http.MethodDelete, path, ""},
			{"get hosts", h.ListEventTypeHosts, http.MethodGet, path + "/hosts", ""},
			{"put hosts", h.SetEventTypeHosts, http.MethodPut, path + "/hosts", `{"hosts":[{"user_id":"u-other","role":"required","priority":0}]}`},
			{"list questions", h.ListQuestionsAdmin, http.MethodGet, path + "/questions/admin", ""},
			{"create question", h.CreateQuestion, http.MethodPost, path + "/questions", `{"label":"x","type":"text"}`},
			{"duplicate", h.DuplicateEventType, http.MethodPost, path + "/duplicate", ""},
			{"test email", h.SendTestEmail, http.MethodPost, path + "/test-email", `{"type":"confirmation"}`},
		} {
			if rec := etCall(t, h.RequireAuth(c.fn), c.method, c.path, ws.slug, c.body, key); rec.Code != http.StatusNotFound {
				t.Errorf("%s: %s on another person's event type: %d; want 404", who, c.name, rec.Code)
			}
		}
	}
	var name, ownerID string
	var public, archived, copies int
	if err := ws.db.QueryRow(`SELECT name, user_id, is_public, archived_at IS NOT NULL FROM event_types WHERE id = ?`, ws.etID).Scan(&name, &ownerID, &public, &archived); err != nil {
		t.Fatalf("event type gone after other people's requests: %v", err)
	}
	if name != "Test Meeting" || ownerID != ws.memberID || public != 1 || archived != 0 {
		t.Errorf("event type changed by someone else: name=%q owner=%q public=%d archived=%d", name, ownerID, public, archived)
	}
	if err := ws.db.QueryRow(`SELECT COUNT(*) FROM event_types`).Scan(&copies); err != nil || copies != 1 {
		t.Errorf("%d event types exist; want only the member's own (%v)", copies, err)
	}

	// Its owner still does all of it, the list toggle included.
	rec := etCall(t, h.RequireAuth(h.PatchEventType), http.MethodPatch, path, ws.slug, `{"is_public":false}`, ws.memberKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner takes it off the booking page: %d - %s", rec.Code, rec.Body.String())
	}
	if err := ws.db.QueryRow(`SELECT is_public FROM event_types WHERE id = ?`, ws.etID).Scan(&public); err != nil || public != 0 {
		t.Errorf("is_public after the owner's toggle = %d (%v); want 0", public, err)
	}
}

// An assigned host still sees the event type read-only: admin rights are not handed to
// hosts, and can_edit says so explicitly.
func TestEventTypes_hostStaysReadOnly(t *testing.T) {
	ws := setupAdminWorkspace(t)
	h := ws.h
	if _, err := ws.db.Exec(`INSERT INTO event_type_hosts (id,event_type_id,user_id,role,priority) VALUES ('eth-other',?,?,'rotation',1)`, ws.etID, ws.otherID); err != nil {
		t.Fatal(err)
	}
	it, ok := listETs(t, h, ws.otherKey, "")[ws.slug]
	if !ok || it.Owned || it.CanEdit {
		t.Errorf("host list: %+v (present=%v); want present, owned=false, can_edit=false", it, ok)
	}
	rec := etCall(t, h.RequireAuth(h.GetEventType), http.MethodGet, "/v1/event-types/"+ws.slug, ws.slug, "", ws.otherKey)
	var got etAdminItem
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.CanEdit || got.OwnerEmail != "member@example.com" {
		t.Errorf("host get: %d %+v; want 200, can_edit=false, the owner's email", rec.Code, got)
	}
	if rec := etCall(t, h.RequireAuth(h.PatchEventType), http.MethodPatch, "/v1/event-types/"+ws.slug, ws.slug, `{"name":"Hijacked"}`, ws.otherKey); rec.Code != http.StatusNotFound {
		t.Errorf("host patch: %d; want 404", rec.Code)
	}
}

// A Zoom location with no manual link is valid only if the event type's owner has Zoom
// connected. Somebody else's connection in the same account does not count.
func TestPatchEventType_zoomLocationNeedsTheOwnersOwnConnection(t *testing.T) {
	ws := setupAdminWorkspace(t)
	zc, err := zoom.New(ws.db, "client", "secret", "http://localhost/zoom/callback", strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	ws.h.SetZoom(zc)
	// Zoom is behind the `zoom` flag; the type's owner has it.
	ws.h.SetFlagForTest(t, featureflag.Zoom, ws.memberID, true)
	patch := func() *httptest.ResponseRecorder {
		return etCall(t, ws.h.RequireAuth(ws.h.PatchEventType), http.MethodPatch, "/v1/event-types/"+ws.slug, ws.slug, `{"location_type":"zoom","location_value":""}`, ws.memberKey)
	}

	// Only an admin in the same account has Zoom: not good enough.
	if _, err := ws.db.Exec(`INSERT INTO zoom_connections (user_id, access_token_enc) VALUES (?, 'x')`, ws.adminID); err != nil {
		t.Fatal(err)
	}
	if rec := patch(); rec.Code != http.StatusBadRequest {
		t.Fatalf("zoom with only the admin connected: %d — %s; want 400, another person's Zoom does not count", rec.Code, rec.Body.String())
	}

	// The owner connects Zoom: now the same edit is valid.
	if _, err := ws.db.Exec(`INSERT INTO zoom_connections (user_id, access_token_enc) VALUES (?, 'x')`, ws.memberID); err != nil {
		t.Fatal(err)
	}
	if rec := patch(); rec.Code != http.StatusOK {
		t.Fatalf("zoom with the owner connected: %d — %s; want 200", rec.Code, rec.Body.String())
	}
}
