package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/personallink"
)

// The Personal links list says a link is outside the owner's hours only when one of its
// windows really is, worked out window by window from the owner's hours as they are now.
// The link's own "allowed outside hours" switch says nothing about it: a link made while
// exceptions were allowed, offering ten to noon on a working day, is not outside anything.
// (Maya's note 19; J, 2026-12-05.)
func TestPersonalLinksAdmin_outsideHoursIsWorkedOutPerWindow(t *testing.T) {
	f := newOwnerFixture(t)
	f.workWeek(t) // Monday to Friday, 9 to 5, in the owner's time zone

	var tz string
	if err := f.h.db.QueryRow(`SELECT iana_timezone FROM users WHERE id = ?`, f.userID).Scan(&tz); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
	// A Wednesday and the Saturday after it, a week or more ahead.
	wed := time.Now().In(loc).AddDate(0, 0, 7)
	for wed.Weekday() != time.Wednesday {
		wed = wed.AddDate(0, 0, 1)
	}
	at := func(day time.Time, hour int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, loc)
	}
	sat := wed.AddDate(0, 0, 3)
	span := func(day time.Time, from, to int) personallink.Window {
		return personallink.Window{Start: at(day, from), End: at(day, to)}
	}

	for _, c := range []struct {
		guest   string
		allowed bool // the link's own switch
		windows []personallink.Window
	}{
		{"Inside, switch on", true, []personallink.Window{span(wed, 10, 12)}},
		{"Inside, switch off", false, []personallink.Window{span(wed, 10, 12)}},
		{"Runs past five", true, []personallink.Window{span(wed, 16, 18)}},
		{"One of two at the weekend", true, []personallink.Window{span(wed, 10, 12), span(sat, 10, 12)}},
		{"The whole working day", false, []personallink.Window{span(wed, 9, 17)}},
	} {
		if _, _, err := f.h.personalLinks().Create(context.Background(), personallink.CreateParams{
			UserID: f.userID, EventTypeID: f.etID, GuestName: c.guest, OutsideAvailability: c.allowed, Windows: c.windows,
		}); err != nil {
			t.Fatalf("%s: %v", c.guest, err)
		}
	}

	rec := f.do(t, f.h.ListPersonalLinks, http.MethodGet, "/v1/personal-links", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d - %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Links []personalLinkJSON `json:"links"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	want := map[string][]bool{
		"Inside, switch on":         {false},
		"Inside, switch off":        {false},
		"Runs past five":            {true},
		"One of two at the weekend": {false, true},
		"The whole working day":     {false},
	}
	if len(out.Links) != len(want) {
		t.Fatalf("%d links listed; want %d", len(out.Links), len(want))
	}
	for _, l := range out.Links {
		w, ok := want[l.GuestName]
		if !ok || len(l.Windows) != len(w) {
			t.Fatalf("unexpected link %q with %d windows", l.GuestName, len(l.Windows))
		}
		any := false
		for i := range w {
			any = any || w[i]
			if l.Windows[i].OutsideHours != w[i] {
				t.Errorf("%s, window %d: outside hours = %v, want %v", l.GuestName, i+1, l.Windows[i].OutsideHours, w[i])
			}
		}
		if l.OutsideHours != any {
			t.Errorf("%s: link outside hours = %v, want %v", l.GuestName, l.OutsideHours, any)
		}
	}

	// The hours as they are now: widen Wednesday and the link that ran past five is inside.
	if _, err := f.h.db.Exec(`UPDATE availability_rules SET end_time = '19:00' WHERE user_id = ? AND day_of_week = 3`, f.userID); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, f.h.ListPersonalLinks, http.MethodGet, "/v1/personal-links", "")
	out.Links = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, l := range out.Links {
		if l.GuestName == "Runs past five" && l.OutsideHours {
			t.Error("after the owner's hours were widened to cover it, the link still says outside hours")
		}
	}
}

// A link's row says how long the meeting is, and says a booked meeting is outside the
// owner's hours only when the meeting itself is. The times the link offered say nothing
// about that: here the link offers five to six and half past eight in the evening, and the
// meeting booked at five is inside the hours or outside them as the hours stand.
func TestPersonalLinksAdmin_lengthAndTheBookedMeetingsOwnHours(t *testing.T) {
	f := newLinkPageFixture(t, false)
	hours := func(from, to string) {
		t.Helper()
		if _, err := f.h.db.Exec(`DELETE FROM availability_rules WHERE user_id = ?`, f.userID); err != nil {
			t.Fatal(err)
		}
		for wd := 0; wd <= 6; wd++ {
			if _, err := f.h.db.Exec(`INSERT INTO availability_rules (id, user_id, day_of_week, start_time, end_time) VALUES (?, ?, ?, ?, ?)`,
				fmt.Sprintf("all-%d", wd), f.userID, wd, from, to); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Not booked: the meeting type's length, and nothing said about a meeting there is not.
	row := f.listedLink(t)
	if row.DurationMinutes != 30 || row.BookedOutsideHours {
		t.Fatalf("unbooked link: %d minutes, booked outside hours = %v; want 30, false", row.DurationMinutes, row.BookedOutsideHours)
	}

	f.bookedID(t, f.book("intro", f.at(17, 0)))
	f.waitFor(t, "bill@example.com", 1)

	// Hours that cover the meeting: not outside, though the link's other time slot is.
	hours("09:00", "18:00")
	row = f.listedLink(t)
	if row.Status != "booked" || row.DurationMinutes != 30 {
		t.Fatalf("booked link: status %q, %d minutes; want booked, 30", row.Status, row.DurationMinutes)
	}
	if row.BookedOutsideHours {
		t.Error("a meeting at five, inside nine to six, is listed as outside the owner's hours")
	}
	if !row.OutsideHours {
		t.Error("the link's evening time slot is outside nine to six; the link should still say so")
	}

	// Hours that stop before it: the meeting itself is outside.
	hours("09:00", "12:00")
	if row = f.listedLink(t); !row.BookedOutsideHours {
		t.Error("a meeting at five, with hours nine to noon, is not listed as outside the owner's hours")
	}

	// Where the guest may pick any meeting type there is no one length to give.
	any := newLinkPageFixture(t, true)
	if row := any.listedLink(t); row.DurationMinutes != 0 {
		t.Errorf("a link for any meeting type lists %d minutes; want none", row.DurationMinutes)
	}
}
