package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/livekit"
)

// BookMeet's own video rooms are not offered (docs/parked/built-in-video.md): even with a
// video server set, a meeting type cannot be given the room as its location and the server
// cannot be set or changed. What already exists is left alone.
func TestBuiltInVideo_isNotOffered(t *testing.T) {
	h, database, key, _ := setupWorkspaceWithDB(t)
	// A video server from before the offer was withdrawn.
	h.SetLiveKit(livekit.New("wss://lk.example.com", "key", "secret", [32]byte{1, 2, 3}))
	slug, id := seedEventTypeHTTP(t, h, key)

	do := func(serve http.HandlerFunc, method, path, body string, pathValues ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := authReq(method, path, body, key)
		for i := 0; i+1 < len(pathValues); i += 2 {
			req.SetPathValue(pathValues[i], pathValues[i+1])
		}
		rec := httptest.NewRecorder()
		h.RequireAuth(serve)(rec, req)
		return rec
	}

	// A new meeting type cannot be given it.
	rec := do(h.CreateEventType, http.MethodPost, "/v1/event-types",
		`{"slug":"video-new","name":"Video","duration_minutes":30,"location_type":"livekit"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not offered") {
		t.Fatalf("create with the video room: %d %s; want 400 saying it is not offered", rec.Code, rec.Body.String())
	}
	// An existing one cannot be moved to it.
	rec = do(h.PatchEventType, http.MethodPatch, "/v1/event-types/"+slug, `{"location_type":"livekit"}`, "slug", slug)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not offered") {
		t.Fatalf("move to the video room: %d %s; want 400 saying it is not offered", rec.Code, rec.Body.String())
	}
	var loc string
	if err := database.QueryRow(`SELECT location_type FROM event_types WHERE id = ?`, id).Scan(&loc); err != nil || loc == "livekit" {
		t.Fatalf("location after the refused move = %q (%v); it must not be the video room", loc, err)
	}

	// One that already has it can still be edited: its other fields, and its location away.
	if _, err := database.Exec(`UPDATE event_types SET location_type = 'livekit', location_value = '' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	rec = do(h.PatchEventType, http.MethodPatch, "/v1/event-types/"+slug, `{"name":"Renamed","location_type":"livekit"}`, "slug", slug)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename a type that already has the video room: %d %s; want 200", rec.Code, rec.Body.String())
	}
	types, upcoming, err := h.BuiltInVideoLeftovers(context.Background())
	if err != nil || types != 1 || upcoming != 0 {
		t.Fatalf("leftovers = %d types, %d bookings (%v); want 1 and 0", types, upcoming, err)
	}
	// A copy of it does not inherit the room.
	rec = do(h.DuplicateEventType, http.MethodPost, "/v1/event-types/"+slug+"/duplicate", "", "slug", slug)
	if rec.Code != http.StatusCreated {
		t.Fatalf("duplicate: %d %s; want 201", rec.Code, rec.Body.String())
	}
	var copyOf struct {
		LocationType string `json:"location_type"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &copyOf); err != nil || copyOf.LocationType != "in_person" {
		t.Fatalf("the copy's location = %q (%v); want in_person: %s", copyOf.LocationType, err, rec.Body.String())
	}
	if types, _, _ := h.BuiltInVideoLeftovers(context.Background()); types != 1 {
		t.Fatalf("after a copy, %d types use the video room; want still 1", types)
	}
	rec = do(h.PatchEventType, http.MethodPatch, "/v1/event-types/"+slug, `{"location_type":"in_person","location_value":""}`, "slug", slug)
	if rec.Code != http.StatusOK {
		t.Fatalf("move a type away from the video room: %d %s; want 200", rec.Code, rec.Body.String())
	}

	// The video server: shown as not offered, cannot be set or changed, can be removed.
	rec = do(h.GetLiveKitSettings, http.MethodGet, "/v1/settings/livekit", "")
	var got struct {
		Offered *bool `json:"offered"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Offered == nil || *got.Offered {
		t.Fatalf("settings say offered = %v (%v); want false: %s", got.Offered, err, rec.Body.String())
	}
	rec = do(h.PatchLiveKitSettings, http.MethodPatch, "/v1/settings/livekit",
		`{"url":"wss://other.example.com","api_key":"k","api_secret":"s"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("set a video server: %d %s; want 409", rec.Code, rec.Body.String())
	}
	var storedURL string
	_ = database.QueryRow(`SELECT COALESCE(livekit_url,'') FROM server_settings WHERE id = 1`).Scan(&storedURL)
	if storedURL != "" {
		t.Fatalf("a refused video server was stored: %q", storedURL)
	}
	rec = do(h.PatchLiveKitSettings, http.MethodPatch, "/v1/settings/livekit", `{"url":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("remove the video server: %d %s; want 200", rec.Code, rec.Body.String())
	}
}

// The parked path is whole: with the offer switched back on, a meeting type takes the room
// as before. Nothing in the product switches it on.
func TestBuiltInVideo_theParkedOfferStillWorks(t *testing.T) {
	h, _, key, _ := setupWorkspaceWithDB(t)
	h.SetLiveKit(livekit.New("wss://lk.example.com", "key", "secret", [32]byte{1, 2, 3}))
	h.SetBuiltInVideoOffered(true)
	rec := httptest.NewRecorder()
	h.RequireAuth(h.CreateEventType)(rec, authReq(http.MethodPost, "/v1/event-types",
		`{"slug":"video-on","name":"Video","duration_minutes":30,"location_type":"livekit"}`, key))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with the video room, offer on: %d %s; want 201", rec.Code, rec.Body.String())
	}
}

// What the start-up log counts: meetings still to come that have a room, not past or
// cancelled ones.
func TestBuiltInVideo_leftoversCountsOnlyMeetingsStillToCome(t *testing.T) {
	h, database, key, userID := setupWorkspaceWithDB(t)
	_, etID := seedEventTypeHTTP(t, h, key)
	at := func(d time.Duration) string { return time.Now().UTC().Add(d).Format(time.RFC3339) }
	for _, b := range []struct{ id, start, end, status, room string }{
		{"lv-future", at(24 * time.Hour), at(25 * time.Hour), "confirmed", "booking-lv-future"},
		{"lv-past", at(-48 * time.Hour), at(-47 * time.Hour), "confirmed", "booking-lv-past"},
		{"lv-cancelled", at(48 * time.Hour), at(49 * time.Hour), "cancelled", "booking-lv-cancelled"},
		{"lv-no-room", at(72 * time.Hour), at(73 * time.Hour), "confirmed", ""},
	} {
		if _, err := database.Exec(`
			INSERT INTO bookings (id, event_type_id, host_id, start_at, end_at, status, livekit_room)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, b.id, etID, userID, b.start, b.end, b.status, b.room); err != nil {
			t.Fatalf("seed booking %s: %v", b.id, err)
		}
	}
	types, upcoming, err := h.BuiltInVideoLeftovers(context.Background())
	if err != nil || types != 0 || upcoming != 1 {
		t.Fatalf("leftovers = %d types, %d bookings (%v); want 0 and 1", types, upcoming, err)
	}
}
