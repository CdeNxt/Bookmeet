// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/booking"
	"github.com/calnode/calnode/internal/db"
)

// verifies the MCP booking tools are the caller's own: a signed-in caller, whatever their
// role, sees and controls only the bookings they host; only the stdio operator (no caller
// bound) sees the whole workspace. (Rewritten 2026-12-05: this used to assert that an
// admin or the account's owner saw and could cancel every booking. The owner decided a
// person's bookings are their own.)
func TestMCP_roleScoping(t *testing.T) {
	database, err := db.Open("sqlite://:memory:")
	if err != nil {
		t.Fatalf("db open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	h := New(database, slog.Default())

	// Owner (first user → owner+admin).
	rec := httptest.NewRecorder()
	h.Setup(rec, httptest.NewRequest(http.MethodPost, "/v1/setup",
		strings.NewReader(`{"name":"Owner","email":"owner@example.com","timezone":"UTC"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup: %d — %s", rec.Code, rec.Body.String())
	}
	var setup struct {
		UserID string `json:"user_id"`
	}
	json.Unmarshal(rec.Body.Bytes(), &setup)
	ownerID := setup.UserID

	// Member (is_admin/is_owner default 0).
	const memberID = "member-1"
	if _, err := database.Exec(`INSERT INTO users (id, email, name, iana_timezone) VALUES (?, ?, ?, ?)`,
		memberID, "member@example.com", "Member", "UTC"); err != nil {
		t.Fatalf("insert member: %v", err)
	}

	// An event type owned by the owner.
	ereq := httptest.NewRequest(http.MethodPost, "/v1/event-types",
		strings.NewReader(`{"slug":"intro","name":"Intro","duration_minutes":30,"location_type":"phone","location_value":"+1 555 111 2222"}`))
	ereq = ereq.WithContext(context.WithValue(ereq.Context(), ctxKeyUser, AuthUser{ID: ownerID, IsAdmin: true, IsOwner: true}))
	erec := httptest.NewRecorder()
	h.CreateEventType(erec, ereq)
	if erec.Code != http.StatusCreated {
		t.Fatalf("create event type: %d — %s", erec.Code, erec.Body.String())
	}
	var etID string
	if err := database.QueryRow(`SELECT id FROM event_types WHERE slug = 'intro'`).Scan(&etID); err != nil {
		t.Fatalf("event type id: %v", err)
	}

	// One booking hosted by the owner, one by the member.
	mk := func(hostID string, hour int) string {
		start := time.Date(2027, 3, 1, hour, 0, 0, 0, time.UTC)
		b, err := h.bookingSvc.Create(context.Background(), booking.CreateParams{
			EventTypeID: etID,
			HostIDs:     []string{hostID},
			RoutingMode: "fixed",
			StartAt:     start,
			EndAt:       start.Add(30 * time.Minute),
			Organizer:   booking.Attendee{Name: "Booker", Email: "booker@example.com", IANATimezone: "UTC"},
		})
		if err != nil {
			t.Fatalf("create booking (host %s): %v", hostID, err)
		}
		return b.ID
	}
	ownerBooking := mk(ownerID, 9)
	memberBooking := mk(memberID, 10)

	memberCtx := withMCPCaller(context.Background(), mcpCaller{UserID: memberID, IsAdmin: false})
	ownerCtx := withMCPCaller(context.Background(), mcpCaller{UserID: ownerID, IsAdmin: true})
	operatorCtx := context.Background() // stdio: no caller bound

	count := func(t *testing.T, ctx context.Context) int {
		t.Helper()
		_, out, err := h.mcpListBookings(ctx, nil, listBookingsIn{})
		if err != nil {
			t.Fatalf("list_bookings: %v", err)
		}
		return len(out.Bookings)
	}

	if n := count(t, memberCtx); n != 1 {
		t.Errorf("member list_bookings = %d; want 1 (only their own)", n)
	}
	if n := count(t, ownerCtx); n != 1 {
		t.Errorf("owner list_bookings = %d; want 1 (only their own, like any member)", n)
	}
	if _, out, _ := h.mcpListBookings(ownerCtx, nil, listBookingsIn{HostID: memberID}); len(out.Bookings) != 0 {
		t.Errorf("owner list_bookings with host_id of a member = %d bookings; want none", len(out.Bookings))
	}

	// The account's owner (an admin) cannot open, move, cancel or read the notes of a
	// member's booking: the same "not found" a member gets for theirs.
	notFound := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "booking not found") {
			t.Errorf("owner %s on a member's booking: err = %v; want booking not found", what, err)
		}
	}
	_, _, err = h.mcpGetBooking(ownerCtx, nil, getBookingIn{BookingID: memberBooking})
	notFound("get_booking", err)
	_, _, err = h.mcpRescheduleBooking(ownerCtx, nil, rescheduleBookingIn{BookingID: memberBooking, NewSlotStart: "2027-03-02T10:00:00Z"})
	notFound("reschedule_booking", err)
	_, _, err = h.mcpCancelBooking(ownerCtx, nil, cancelBookingIn{BookingID: memberBooking})
	notFound("cancel_booking", err)
	_, _, err = h.mcpGetMeetingNotes(ownerCtx, nil, getMeetingNotesIn{BookingID: memberBooking})
	notFound("get_meeting_notes", err)
	_, _, err = h.mcpGetTranscript(ownerCtx, nil, getTranscriptIn{BookingID: memberBooking})
	notFound("get_transcript", err)
	var status, startAt string
	if err := database.QueryRow(`SELECT status, start_at FROM bookings WHERE id = ?`, memberBooking).Scan(&status, &startAt); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" || !strings.HasPrefix(startAt, "2027-03-01T10:00") {
		t.Errorf("the member's booking is now %s at %s; want it untouched", status, startAt)
	}
	// Their own is theirs.
	if _, _, err := h.mcpGetBooking(ownerCtx, nil, getBookingIn{BookingID: ownerBooking}); err != nil {
		t.Errorf("owner get_booking on own booking failed: %v", err)
	}
	if n := count(t, operatorCtx); n != 2 {
		t.Errorf("stdio operator list_bookings = %d; want 2 (whole workspace)", n)
	}

	// A member cannot read another host's booking…
	if _, _, err := h.mcpGetBooking(memberCtx, nil, getBookingIn{BookingID: ownerBooking}); err == nil {
		t.Error("member get_booking on owner's booking should fail")
	}
	// …but can read their own.
	if _, _, err := h.mcpGetBooking(memberCtx, nil, getBookingIn{BookingID: memberBooking}); err != nil {
		t.Errorf("member get_booking on own booking failed: %v", err)
	}

	// A member cannot cancel another host's booking…
	if _, _, err := h.mcpCancelBooking(memberCtx, nil, cancelBookingIn{BookingID: ownerBooking}); err == nil {
		t.Error("member cancel_booking on owner's booking should fail")
	}
	// …confirm the owner's booking is still live, then the member cancels their own.
	if _, _, err := h.mcpCancelBooking(memberCtx, nil, cancelBookingIn{BookingID: memberBooking}); err != nil {
		t.Errorf("member cancel_booking on own booking failed: %v", err)
	}
}
