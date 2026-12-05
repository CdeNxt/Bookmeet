package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/booking"
)

// Review note 17.9. GET /v1/bookings/{id} needs no sign-in: whoever holds a booking's id
// can read it. That is safe only while two things hold, and this test holds them:
//
//   - the id cannot be guessed (a version 4 UUID from crypto/rand);
//   - the answer says nothing about the guest: no name, no email, no note, no answers.
//
// The fields are listed here on purpose. Adding one to the public answer means deciding
// that everyone who holds the id (the guest, everyone on the invite, whose .ics UID is the
// id) may read it, and then adding it to this list.
func TestPublicBookingLookup_saysNothingAboutTheGuest(t *testing.T) {
	f := newInviteFixture(t, false)
	b, _ := f.modeBooking(t, booking.InviteByCalendar)
	id := b.ID
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(id) {
		t.Fatalf("booking id %q is not a random (version 4) UUID", id)
	}

	// No session, no key: as anyone on the internet.
	req := httptest.NewRequest(http.MethodGet, "/v1/bookings/"+id, nil)
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	f.h.GetBooking(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("lookup: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, secret := range []string{inviteBookerEmail, "Guest", "attendee", "notes", "answers", "manage"} {
		if strings.Contains(body, secret) {
			t.Errorf("the public lookup contains %q: %s", secret, body)
		}
	}
	public := map[string]bool{
		"id": true, "event_type_id": true, "host_id": true, "start_at": true, "end_at": true,
		"status": true, "cancellation_reason": true, "location_type": true, "location_value": true,
		"physical_location": true, "created_at": true, "updated_at": true, "invite_delivery": true,
		"payment_status": true, "amount_paid_cents": true, "amount_paid_currency": true, "confirm_failed": true,
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for field := range got {
		if !public[field] {
			t.Errorf("the public lookup now returns %q. Anyone holding a booking id can read it: decide that on purpose, then list it here", field)
		}
	}

	// An id nobody was given finds nothing.
	req = httptest.NewRequest(http.MethodGet, "/v1/bookings/00000000-0000-4000-8000-000000000000", nil)
	req.SetPathValue("id", "00000000-0000-4000-8000-000000000000")
	rec = httptest.NewRecorder()
	f.h.GetBooking(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("an unknown id: %d, want 404", rec.Code)
	}
}
