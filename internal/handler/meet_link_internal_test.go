package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/booking"
)

// A meeting type set to Google Meet, with no link typed in: the link comes from the host's
// Google Calendar, on the event BookMeet already creates there, and the guest is given it.

const testMeetLink = "https://meet.google.com/abc-defg-hij"

func (f *inviteFixture) createMeetType(t *testing.T, slug, delivery string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, f.h.CreateEventType, http.MethodPost, "/v1/event-types", fmt.Sprintf(
		`{"slug":%q,"name":"Intro","duration_minutes":30,"location_type":"google_meet","location_value":"",`+
			`"max_active_bookings":0,"max_future_days":0,"invite_delivery":%q}`, slug, delivery))
}

func (f *inviteFixture) onBooking(t *testing.T, fn http.HandlerFunc, method, id, action, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, func(w http.ResponseWriter, r *http.Request) {
		r.SetPathValue("id", id)
		fn(w, r)
	}, method, "/v1/bookings/"+id+"/"+action, body)
}

func (f *inviteFixture) storedLocation(t *testing.T, bookingID string) string {
	t.Helper()
	var v string
	if err := f.h.db.QueryRow(`SELECT COALESCE(location_value, '') FROM bookings WHERE id = ?`, bookingID).Scan(&v); err != nil {
		t.Fatalf("read booking: %v", err)
	}
	return v
}

// BookMeet sends the invite itself: the link has to be in the email and in the .ics, since
// the host's calendar invites nobody.
func TestMeetLink_isAddedToTheEventTheEmailAndTheInvite(t *testing.T) {
	f := newInviteFixture(t, true)
	f.cal.meetLink = testMeetLink
	if rec := f.createMeetType(t, "meet", booking.InviteByCalnode); rec.Code != http.StatusCreated {
		t.Fatalf("create a Google Meet meeting type with no link: %d — %s", rec.Code, rec.Body.String())
	}
	id, msg := f.book(t, "meet")

	events := f.cal.events()
	if len(events) != 1 || !events[0].AddMeet {
		t.Fatalf("host calendar events: %+v; want one, asking the calendar to add a Meet link", events)
	}
	if got := f.storedLocation(t, id); got != testMeetLink {
		t.Errorf("the booking's location is %q; want the link the calendar gave, %q", got, testMeetLink)
	}
	if !strings.Contains(msg.Text, testMeetLink) || !strings.Contains(msg.HTML, testMeetLink) {
		t.Errorf("the guest's confirmation does not carry the Meet link:\n%s", msg.Text)
	}
	if ics := icsOf(msg); !strings.Contains(ics, "LOCATION:"+testMeetLink) {
		t.Errorf("the guest's invite has no Meet link as its location:\n%s", ics)
	}
	if hostMsg := f.waitFor(t, inviteHostEmail, 1); !strings.Contains(hostMsg.Text, testMeetLink) {
		t.Errorf("the host's notification does not carry the Meet link:\n%s", hostMsg.Text)
	}
}

// The default: the host's Google Calendar invites the guest. The guest is on the event the
// Meet link is attached to, so Google's own invite carries it; BookMeet's email does too.
func TestMeetLink_theCalendarsOwnInviteCarriesIt(t *testing.T) {
	f := newInviteFixture(t, false)
	f.cal.meetLink = testMeetLink
	if rec := f.createMeetType(t, "meet", booking.InviteByCalendar); rec.Code != http.StatusCreated {
		t.Fatalf("create meeting type: %d — %s", rec.Code, rec.Body.String())
	}
	id, msg := f.book(t, "meet")

	events := f.cal.events()
	if len(events) != 1 || !events[0].AddMeet || events[0].OrganizerEmail != inviteBookerEmail {
		t.Fatalf("host calendar events: %+v; want one with a Meet link and the guest invited on it", events)
	}
	if got := f.storedLocation(t, id); got != testMeetLink {
		t.Errorf("the booking's location is %q; want %q", got, testMeetLink)
	}
	if !strings.Contains(msg.Text, testMeetLink) {
		t.Errorf("the guest's confirmation does not carry the Meet link:\n%s", msg.Text)
	}
}

// A move keeps the same event, so the same link: the calendar is asked to move it, never to
// make a second one, and the guest's new email and invite still carry the link. A cancel
// removes the event, and the Meet with it.
func TestMeetLink_movesWithARescheduleAndGoesWithACancel(t *testing.T) {
	f := newInviteFixture(t, true)
	f.cal.meetLink = testMeetLink
	if rec := f.createMeetType(t, "meet", booking.InviteByCalnode); rec.Code != http.StatusCreated {
		t.Fatalf("create meeting type: %d — %s", rec.Code, rec.Body.String())
	}
	id, _ := f.book(t, "meet")
	f.waitFor(t, inviteHostEmail, 1)

	to := time.Now().UTC().Add(96 * time.Hour).Truncate(24 * time.Hour).Add(14 * time.Hour)
	rec := f.onBooking(t, f.h.RescheduleBooking, http.MethodPatch, id, "reschedule",
		fmt.Sprintf(`{"start_at":%q}`, to.Format(time.RFC3339)))
	if rec.Code != http.StatusOK {
		t.Fatalf("reschedule: %d — %s", rec.Code, rec.Body.String())
	}
	moved := f.waitFor(t, inviteBookerEmail, 2)
	if !strings.Contains(moved.Text, testMeetLink) {
		t.Errorf("the guest's email about the new time does not carry the Meet link:\n%s", moved.Text)
	}
	if ics := icsOf(moved); !strings.Contains(ics, "LOCATION:"+testMeetLink) {
		t.Errorf("the guest's updated invite has no Meet link as its location:\n%s", ics)
	}
	if got := f.storedLocation(t, id); got != testMeetLink {
		t.Errorf("after the move the booking's location is %q; want the same link, %q", got, testMeetLink)
	}
	f.cal.mu.Lock()
	created, movedIDs := len(f.cal.created), append([]string(nil), f.cal.moved...)
	f.cal.mu.Unlock()
	if created != 1 || len(movedIDs) != 1 || movedIDs[0] != "evt-1" {
		t.Errorf("calendar: %d events made, moved %v; want the one event moved, so its Meet link stays", created, movedIDs)
	}

	if rec := f.onBooking(t, f.h.CancelBooking, http.MethodPost, id, "cancel", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d — %s", rec.Code, rec.Body.String())
	}
	f.waitFor(t, inviteBookerEmail, 3)
	deadline := time.Now().Add(3 * time.Second)
	for {
		f.cal.mu.Lock()
		gone := append([]string(nil), f.cal.cancelled...)
		f.cal.mu.Unlock()
		if len(gone) == 1 && gone[0] == "evt-1" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("calendar events removed: %v; want the booking's one event, which takes the Meet with it", gone)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Without a Google Calendar there is nothing to add a link to. Saving says what to do, in
// the words the page uses, and a link typed in by hand still works.
func TestMeetLink_withoutAGoogleCalendarSaysToConnectOne(t *testing.T) {
	f := newInviteFixture(t, false)
	if _, err := f.h.db.Exec(`DELETE FROM calendar_connections`); err != nil {
		t.Fatal(err)
	}
	rec := f.createMeetType(t, "meet", booking.InviteByCalendar)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Connect Google Calendar to add Meet links") {
		t.Fatalf("Google Meet with no calendar and no link: %d — %s; want 400 saying to connect Google Calendar", rec.Code, rec.Body.String())
	}
	rec = f.do(t, f.h.CreateEventType, http.MethodPost, "/v1/event-types",
		`{"slug":"meet","name":"Intro","duration_minutes":30,"location_type":"google_meet",`+
			`"location_value":"`+testMeetLink+`","max_active_bookings":0,"max_future_days":0}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Google Meet with a link typed in: %d — %s", rec.Code, rec.Body.String())
	}
}

// Changing a meeting type from a phone call to Google Meet: the editor sends the emptied
// field as "", which has to replace the phone number. (Sent as null it meant "unchanged",
// the number stayed, and the save failed with "enter a valid Google Meet link".)
func TestMeetLink_aPhoneMeetingTypeCanBeSwitchedToGoogleMeet(t *testing.T) {
	f := newInviteFixture(t, false)
	if rec := f.createEventType(t, "intro", booking.InviteByCalendar); rec.Code != http.StatusCreated {
		t.Fatalf("create a phone meeting type: %d — %s", rec.Code, rec.Body.String())
	}
	patch := func(body string) *httptest.ResponseRecorder {
		return f.do(t, f.h.PatchEventType, http.MethodPatch, "/v1/event-types/intro", body)
	}
	stored := func() string {
		var v string
		if err := f.h.db.QueryRow(`SELECT COALESCE(location_value, '') FROM event_types WHERE slug = 'intro'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	if rec := patch(`{"location_type":"google_meet","location_value":""}`); rec.Code != http.StatusOK {
		t.Fatalf("switch to Google Meet with a Google Calendar connected: %d — %s", rec.Code, rec.Body.String())
	}
	if got := stored(); got != "" {
		t.Errorf("the phone number is still stored as the Meet link: %q", got)
	}

	// The same switch with no Google Calendar says what to do, not that a link is invalid.
	if rec := patch(`{"location_type":"phone","location_value":"+31 20 000 0000"}`); rec.Code != http.StatusOK {
		t.Fatalf("back to a phone call: %d — %s", rec.Code, rec.Body.String())
	}
	if _, err := f.h.db.Exec(`DELETE FROM calendar_connections`); err != nil {
		t.Fatal(err)
	}
	rec := patch(`{"location_type":"google_meet","location_value":""}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Connect Google Calendar to add Meet links") {
		t.Fatalf("switch with no calendar: %d — %s; want 400 saying to connect Google Calendar", rec.Code, rec.Body.String())
	}
	if got := stored(); got != "+31 20 000 0000" {
		t.Errorf("a refused save changed the stored location to %q", got)
	}
}
