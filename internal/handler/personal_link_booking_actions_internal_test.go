package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"
)

// bookingAct sends one of the two requests the admin's booking actions send (the shared
// panel and dialog under frontend/src/lib/components/bookings), as the fixture's owner.
func (f *linkPageFixture) bookingAct(t *testing.T, fn http.HandlerFunc, method, id, action, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, func(w http.ResponseWriter, r *http.Request) {
		r.SetPathValue("id", id)
		fn(w, r)
	}, method, "/v1/bookings/"+id+"/"+action, body)
}

// mailSince waits for the mail a booking action sends in the background to finish
// arriving, and returns it as "to: subject" lines from the n-th message on.
func (f *linkPageFixture) mailSince(t *testing.T, n int) []string {
	t.Helper()
	count := func() int {
		f.mail.mu.Lock()
		defer f.mail.mu.Unlock()
		return len(f.mail.msgs)
	}
	deadline := time.Now().Add(5 * time.Second)
	for last, still := -1, time.Now(); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if c := count(); c != last {
			last, still = c, time.Now()
		} else if c > n && time.Since(still) > 300*time.Millisecond {
			break
		}
	}
	f.mail.mu.Lock()
	defer f.mail.mu.Unlock()
	out := []string{}
	for _, m := range f.mail.msgs[n:] {
		if len(m.To) > 0 {
			out = append(out, m.To[0]+": "+m.Subject)
		}
	}
	sort.Strings(out)
	return out
}

func (f *linkPageFixture) mailCount() int {
	f.mail.mu.Lock()
	defer f.mail.mu.Unlock()
	return len(f.mail.msgs)
}

// listedLink is the fixture's one link as the Personal links page receives it.
func (f *linkPageFixture) listedLink(t *testing.T) personalLinkJSON {
	t.Helper()
	rec := f.do(t, f.h.ListPersonalLinks, http.MethodGet, "/v1/personal-links", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list links: %d - %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Links []personalLinkJSON `json:"links"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Links) != 1 {
		t.Fatalf("list links: %v, %d links", err, len(out.Links))
	}
	return out.Links[0]
}

// A booking made on a personal link is moved and cancelled by the owner exactly as any
// other booking is. The Personal links page and the Bookings page send the same two
// requests (they share one panel and one dialog); this drives those requests at both kinds
// of booking and compares what comes back and what mail goes out. The link's row carries
// what the page shows about its booking, and follows each change.
func TestBookedLink_sameActionsAsAnyBooking(t *testing.T) {
	f := newLinkPageFixture(t, false)

	// An ordinary booking, made on the public page, and one made on Bill's link.
	plainID, _ := f.inviteFixture.book(t, "intro")
	linkID := f.bookedID(t, f.book("intro", f.at(17, 0)))
	f.waitFor(t, "bill@example.com", 1)
	f.mailSince(t, 0) // let both confirmations finish

	// What the Personal links page shows for the booked link.
	row := f.listedLink(t)
	if row.Status != "booked" || row.BookingID != linkID {
		t.Fatalf("booked link listed as %q with booking %q; want booked, %q", row.Status, row.BookingID, linkID)
	}
	if row.BookedByName != "Bill Mathers" || row.BookedByEmail != "bill@example.com" || row.BookedEventTypeSlug != "intro" {
		t.Errorf("who booked = %q <%s> on %q", row.BookedByName, row.BookedByEmail, row.BookedEventTypeSlug)
	}
	if row.BookedStart != f.at(17, 0).Format(time.RFC3339) || row.BookedEnd != f.at(17, 30).Format(time.RFC3339) {
		t.Errorf("meeting time = %s to %s; want 17:00 to 17:30 on the link's day", row.BookedStart, row.BookedEnd)
	}
	if at, err := time.Parse(time.RFC3339, row.BookedAt); err != nil || time.Since(at) > time.Minute || time.Since(at) < 0 {
		t.Errorf("when it was booked = %q (%v); want a moment ago", row.BookedAt, err)
	}

	type outcome struct {
		code    int
		status  string
		start   string
		end     string
		mail    []string
		general string
	}
	// One action on one booking: the answer, and the mail it sends, with this booking's
	// guest written as "<guest>" so the two bookings can be compared line for line.
	act := func(fn http.HandlerFunc, method, id, action, body, guestName, guestEmail string) outcome {
		t.Helper()
		before := f.mailCount()
		rec := f.bookingAct(t, fn, method, id, action, body)
		var b struct {
			Status  string `json:"status"`
			StartAt string `json:"start_at"`
			EndAt   string `json:"end_at"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &b)
		o := outcome{code: rec.Code, status: b.Status, start: b.StartAt, end: b.EndAt}
		if rec.Code != http.StatusOK {
			o.general = rec.Body.String()
			return o
		}
		for _, line := range f.mailSince(t, before) {
			line = strings.ReplaceAll(line, guestEmail, "<guest>")
			o.mail = append(o.mail, strings.ReplaceAll(line, guestName, "<guest>"))
		}
		sort.Strings(o.mail)
		return o
	}
	same := func(what string, link, plain outcome, wantStatus string) {
		t.Helper()
		if link.code != http.StatusOK || plain.code != http.StatusOK {
			t.Fatalf("%s: link booking %d %s, ordinary booking %d %s", what, link.code, link.general, plain.code, plain.general)
		}
		if link.status != wantStatus || plain.status != wantStatus {
			t.Errorf("%s: status %q on the link's booking, %q on the ordinary one; want %q", what, link.status, plain.status, wantStatus)
		}
		if len(link.mail) == 0 {
			t.Errorf("%s: no mail went out for the link's booking", what)
		}
		if fmt.Sprint(link.mail) != fmt.Sprint(plain.mail) {
			t.Errorf("%s sends different mail:\n  link's booking:   %v\n  ordinary booking: %v", what, link.mail, plain.mail)
		}
	}

	// Reschedule. The times offered are the meeting type's own (GET …/slots, the same for
	// both), so the owner may move a link's booking outside the windows the guest was given,
	// as on the Bookings page.
	day4, _ := time.Parse("2006-01-02", date(4))
	toLink, toPlain := day4.Add(9*time.Hour), day4.Add(13*time.Hour)
	body := func(at time.Time) string { return fmt.Sprintf(`{"start_at":%q}`, at.Format(time.RFC3339)) }
	movedLink := act(f.h.RescheduleBooking, http.MethodPatch, linkID, "reschedule", body(toLink), "Bill Mathers", "bill@example.com")
	movedPlain := act(f.h.RescheduleBooking, http.MethodPatch, plainID, "reschedule", body(toPlain), "Guest", inviteBookerEmail)
	same("reschedule", movedLink, movedPlain, "confirmed")
	if movedLink.start != toLink.Format(time.RFC3339) || movedPlain.start != toPlain.Format(time.RFC3339) {
		t.Errorf("moved to %s and %s; want %s and %s", movedLink.start, movedPlain.start, toLink.Format(time.RFC3339), toPlain.Format(time.RFC3339))
	}
	if row = f.listedLink(t); row.Status != "booked" || row.BookedStart != toLink.Format(time.RFC3339) {
		t.Errorf("after the move the link's row says %q at %s; want booked at the new time", row.Status, row.BookedStart)
	}

	// A time someone else holds is refused for both alike.
	if rec := f.bookingAct(t, f.h.RescheduleBooking, http.MethodPatch, linkID, "reschedule", body(toPlain)); rec.Code != http.StatusConflict {
		t.Errorf("moving the link's booking onto another booking: %d; want 409", rec.Code)
	}

	// Cancel.
	gone := act(f.h.CancelBooking, http.MethodPost, linkID, "cancel", `{}`, "Bill Mathers", "bill@example.com")
	gonePlain := act(f.h.CancelBooking, http.MethodPost, plainID, "cancel", `{}`, "Guest", inviteBookerEmail)
	same("cancel", gone, gonePlain, "cancelled")

	// One active booking per link: the cancel gives the link back, and the list says so at
	// once, with nothing left of the booking on the row.
	row = f.listedLink(t)
	if row.Status != "open" || !row.Active || row.BookingID != "" || row.BookedStart != "" || row.BookedByName != "" {
		t.Errorf("after the cancel the link's row is %+v; want open, with no booking", row)
	}
	// The owner's own AI app is told the same (its tools are the same two actions:
	// reschedule_booking and cancel_booking, by the booking_id on the link).
	_, lo, err := f.h.mcpListPersonalLinks(withMCPCaller(context.Background(), mcpCaller{UserID: f.userID}), nil, listPersonalLinksIn{})
	if err != nil || len(lo.Links) != 1 || lo.Links[0].Status != "open" || lo.Links[0].BookingID != "" || lo.Links[0].Booked != nil || !lo.Links[0].Usable {
		t.Errorf("after the cancel an AI app is told %+v (err %v); want one open, usable link with no booking", lo.Links, err)
	}
	// Bill can book it again until it runs out.
	if rec := f.book("intro", f.at(17, 30)); rec.Code != http.StatusCreated {
		t.Fatalf("booking the link again after the cancel: %d - %s", rec.Code, rec.Body.String())
	}
	if row = f.listedLink(t); row.Status != "booked" || row.BookedStart != f.at(17, 30).Format(time.RFC3339) {
		t.Errorf("booked again, the row says %q at %s", row.Status, row.BookedStart)
	}
}

// Another member of the organisation sees none of it: not the link, not who booked it, and
// cannot move or cancel its booking.
func TestBookedLink_isTheOwnersAlone(t *testing.T) {
	f := newLinkPageFixture(t, false)
	linkID := f.bookedID(t, f.book("intro", f.at(17, 0)))

	if _, err := f.h.db.Exec(`INSERT INTO users (id, email, name, iana_timezone, is_admin) VALUES ('u-other', 'other@host.example', 'Other Member', 'UTC', 0)`); err != nil {
		t.Fatal(err)
	}
	as := func(fn http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", linkID)
		rec := httptest.NewRecorder()
		fn(rec, req.WithContext(context.WithValue(req.Context(), ctxKeyUser, AuthUser{ID: "u-other", Email: "other@host.example", Name: "Other Member"})))
		return rec
	}

	rec := as(f.h.ListPersonalLinks, http.MethodGet, "/v1/personal-links", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Bill") || strings.Contains(rec.Body.String(), linkID) {
		t.Fatalf("another member's list: %d - %s", rec.Code, rec.Body.String())
	}
	day4, _ := time.Parse("2006-01-02", date(4))
	if rec = as(f.h.RescheduleBooking, http.MethodPatch, "/v1/bookings/"+linkID+"/reschedule",
		fmt.Sprintf(`{"start_at":%q}`, day4.Add(9*time.Hour).Format(time.RFC3339))); rec.Code != http.StatusNotFound {
		t.Errorf("another member moving the booking: %d; want 404", rec.Code)
	}
	if rec = as(f.h.CancelBooking, http.MethodPost, "/v1/bookings/"+linkID+"/cancel", `{}`); rec.Code != http.StatusNotFound {
		t.Errorf("another member cancelling the booking: %d; want 404", rec.Code)
	}
	if row := f.listedLink(t); row.Status != "booked" || row.BookedStart != f.at(17, 0).Format(time.RFC3339) {
		t.Errorf("after another member's tries the link's row says %q at %s; want it untouched", row.Status, row.BookedStart)
	}
}
