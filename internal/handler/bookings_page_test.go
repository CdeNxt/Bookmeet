package handler_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/booking"
	"github.com/calnode/calnode/internal/handler"
)

// The Bookings page: a person's own bookings, under three chips (Upcoming, Past,
// Cancelled), searched and narrowed by date on the server, with the chosen chips saved for
// that person.

type pageResp struct {
	Items []struct {
		ID            string `json:"id"`
		Status        string `json:"status"`
		Group         string `json:"group"`
		EventTypeName string `json:"event_type_name"`
		EventTypeSlug string `json:"event_type_slug"`
	} `json:"items"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
	View   []string       `json:"view"`
	Show   []string       `json:"show"`
}

func pageList(t *testing.T, h *handler.Handler, apiKey, query string) pageResp {
	t.Helper()
	req := authReq(http.MethodGet, "/v1/bookings"+query, "", apiKey)
	rec := httptest.NewRecorder()
	h.RequireAuth(h.ListBookings)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/bookings%s: %d - %s", query, rec.Code, rec.Body.String())
	}
	var out pageResp
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func pageIDs(r pageResp) []string {
	ids := make([]string, len(r.Items))
	for i, it := range r.Items {
		ids[i] = it.ID
	}
	return ids
}

func sortedIDs(r pageResp) string {
	ids := pageIDs(r)
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

func seedGuest(t *testing.T, db *sql.DB, bookingID, name, email string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO booking_attendees (id,booking_id,name,email,iana_timezone,is_organizer)
		VALUES (?,?,?,?,'UTC',1)`, "a-"+bookingID, bookingID, name, email); err != nil {
		t.Fatalf("seed guest for %s: %v", bookingID, err)
	}
}

// member adds a second person with their own API key.
func member(t *testing.T, db *sql.DB, id, key string, admin int) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES (?,?,?,'UTC',?)`,
		id, id+"@example.com", "Member "+id, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO api_keys (id,user_id,name,key_hash,created_at) VALUES (?,?,'t',?,'2024-01-01')`,
		"k-"+id, id, sha256HexForTest(key)); err != nil {
		t.Fatal(err)
	}
}

// TestBookingsPage_everyStatusIsUnderExactlyOneChip is the regression for "Any status
// does not show cancelled bookings": a booking in each status, to come and already over,
// and the three chips between them return every one, once, under the chip booking.GroupOf
// names. The table's own CHECK allows 'confirmed' and 'cancelled' only; it is lifted here
// so that a status added later (or one the list filter already accepts, 'rescheduled')
// is shown to be listed too, not lost.
func TestBookingsPage_everyStatusIsUnderExactlyOneChip(t *testing.T) {
	h, database, key, ownerID := setupWorkspaceWithDB(t)
	_, etID := seedEventTypeHTTP(t, h, key)
	if _, err := database.Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}

	statuses := []string{"confirmed", "cancelled", "rescheduled", "pending", "no_show", "completed", "something-new"}
	now := time.Now().UTC()
	want := map[string]string{} // booking id -> chip
	day := 0
	for _, status := range statuses {
		for _, when := range []string{"to-come", "over"} {
			day++
			start := now.AddDate(0, 0, day)
			if when == "over" {
				start = now.AddDate(0, 0, -day)
			}
			id := fmt.Sprintf("b-%s-%s", status, when)
			seedBooking(t, database, id, etID, ownerID, start.Format(time.RFC3339), start.Add(30*time.Minute).Format(time.RFC3339), status)
			want[id] = booking.GroupOf(status, start.Add(30*time.Minute), now)
		}
	}
	// What a person expects of the two statuses the table really holds.
	for id, chip := range map[string]string{
		"b-confirmed-to-come": "upcoming", "b-confirmed-over": "past",
		"b-cancelled-to-come": "cancelled", "b-cancelled-over": "cancelled",
	} {
		if want[id] != chip {
			t.Fatalf("%s is under %q; want %q", id, want[id], chip)
		}
	}

	// All three chips on: every booking, once.
	all := pageList(t, h, key, "?show=upcoming,past,cancelled&limit=200")
	if len(all.Items) != len(want) || all.Total != len(want) {
		t.Errorf("all three chips list %d bookings (total %d); want every one of the %d", len(all.Items), all.Total, len(want))
	}
	seen := map[string]int{}
	for _, it := range all.Items {
		seen[it.ID]++
		if it.Group != want[it.ID] {
			t.Errorf("%s is sent with group %q; want %q", it.ID, it.Group, want[it.ID])
		}
	}
	for id := range want {
		if seen[id] != 1 {
			t.Errorf("%s is listed %d times with all three chips on; want once", id, seen[id])
		}
	}

	// Each chip alone: exactly the bookings of that chip, and the number on it.
	under := map[string]int{}
	for _, chip := range booking.Groups {
		got := pageList(t, h, key, "?limit=200&show="+chip)
		n := 0
		for _, c := range want {
			if c == chip {
				n++
			}
		}
		if len(got.Items) != n || got.Total != n || all.Counts[chip] != n || got.Counts[chip] != n {
			t.Errorf("chip %s: %d listed, total %d, count %d; want %d", chip, len(got.Items), got.Total, got.Counts[chip], n)
		}
		for _, it := range got.Items {
			under[it.ID]++
			if want[it.ID] != chip || it.Group != chip {
				t.Errorf("chip %s lists %s (status %s, group %q), which belongs under %s", chip, it.ID, it.Status, it.Group, want[it.ID])
			}
		}
	}
	for id := range want {
		if under[id] != 1 {
			t.Errorf("%s is under %d chips; want exactly one", id, under[id])
		}
	}

	// Two chips: the two together.
	if got := pageList(t, h, key, "?limit=200&show=upcoming,cancelled"); len(got.Items) != all.Counts["upcoming"]+all.Counts["cancelled"] {
		t.Errorf("Upcoming and Cancelled together list %d; want %d", len(got.Items), all.Counts["upcoming"]+all.Counts["cancelled"])
	}

	// What is coming is first, soonest first; then the rest, most recent first.
	got := pageIDs(pageList(t, h, key, "?limit=200&show=upcoming,past"))
	if len(got) < 4 || got[0] != "b-confirmed-to-come" || got[1] != "b-rescheduled-to-come" {
		t.Errorf("order with Upcoming and Past on begins %v; want what is coming, soonest first", got)
	}
	if got[all.Counts["upcoming"]] != "b-confirmed-over" {
		t.Errorf("after what is coming the list goes on with %s; want the most recent past booking, b-confirmed-over", got[all.Counts["upcoming"]])
	}

	// A chip the page does not have is refused, not answered with an empty list.
	req := authReq(http.MethodGet, "/v1/bookings?show=upcoming,everything", "", key)
	rec := httptest.NewRecorder()
	h.RequireAuth(h.ListBookings)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("show=upcoming,everything: %d; want 400", rec.Code)
	}
}

// Search looks through what is coming and what is over alike: by the guest's name, the
// guest's email and the meeting's name, whatever the case.
func TestBookingsPage_searchFindsPastAndUpcoming(t *testing.T) {
	h, database, key, ownerID := setupWorkspaceWithDB(t)
	_, etID := seedEventTypeHTTP(t, h, key) // named "Test Meeting"
	if _, err := database.Exec(`INSERT INTO event_types (id,user_id,slug,name,duration_minutes) VALUES ('et-review',?,'review','Quarterly Review',30)`, ownerID); err != nil {
		t.Fatal(err)
	}
	member(t, database, "u2", "u2-key", 0)

	seedBooking(t, database, "b-past-bill", etID, ownerID, "2020-03-01T10:00:00Z", "2020-03-01T10:30:00Z", "confirmed")
	seedGuest(t, database, "b-past-bill", "Bill Mathers", "bill@acme.example")
	seedBooking(t, database, "b-next-bill", etID, ownerID, "2099-03-01T10:00:00Z", "2099-03-01T10:30:00Z", "confirmed")
	seedGuest(t, database, "b-next-bill", "Bill Mathers", "bill@acme.example")
	seedBooking(t, database, "b-gone-bill", etID, ownerID, "2099-03-02T10:00:00Z", "2099-03-02T10:30:00Z", "cancelled")
	seedGuest(t, database, "b-gone-bill", "Bill Mathers", "bill@acme.example")
	seedBooking(t, database, "b-past-review", "et-review", ownerID, "2020-04-01T10:00:00Z", "2020-04-01T10:30:00Z", "confirmed")
	seedGuest(t, database, "b-past-review", "Kendall Cohan", "kendall@other.example")
	seedBooking(t, database, "b-next-100", etID, ownerID, "2099-05-01T10:00:00Z", "2099-05-01T10:30:00Z", "confirmed")
	seedGuest(t, database, "b-next-100", "100% Solutions_Ltd", "hello@hundred.example")
	// Another member's booking with the same guest: never found by anyone else's search.
	seedBooking(t, database, "b-u2-bill", etID, "u2", "2099-06-01T10:00:00Z", "2099-06-01T10:30:00Z", "confirmed")
	seedGuest(t, database, "b-u2-bill", "Bill Mathers", "bill@acme.example")

	everywhere := "show=upcoming,past,cancelled&q="
	for _, c := range []struct{ what, query, want string }{
		{"the guest's name, any case, across all three", "?" + everywhere + "bILL", "b-gone-bill,b-next-bill,b-past-bill"},
		{"the guest's email", "?" + everywhere + "acme.example", "b-gone-bill,b-next-bill,b-past-bill"},
		{"the meeting's name", "?" + everywhere + "quarterly", "b-past-review"},
		{"past alone", "?show=past&q=bill", "b-past-bill"},
		{"upcoming alone", "?show=upcoming&q=bill", "b-next-bill"},
		{"cancelled alone", "?show=cancelled&q=mathers", "b-gone-bill"},
		{"a per cent sign is a per cent sign", "?" + everywhere + "100%25", "b-next-100"},
		{"an underscore is an underscore", "?" + everywhere + "Solutions_", "b-next-100"},
		{"nothing matches", "?" + everywhere + "nobody", ""},
		{"spaces around the word", "?" + everywhere + "%20kendall%20", "b-past-review"},
	} {
		if got := sortedIDs(pageList(t, h, key, c.query)); got != c.want {
			t.Errorf("%s (%s): got [%s]; want [%s]", c.what, c.query, got, c.want)
		}
	}

	// The numbers on the chips are for the search in force, so the page can say where the
	// matches are when the chosen chip holds none.
	got := pageList(t, h, key, "?show=upcoming&q=quarterly")
	if len(got.Items) != 0 || got.Counts["past"] != 1 || got.Counts["upcoming"] != 0 || got.Counts["cancelled"] != 0 {
		t.Errorf("searching Upcoming for a past meeting: %d listed, counts %v; want none listed and past=1", len(got.Items), got.Counts)
	}

	// Each row carries the meeting's name, not only its slug.
	for _, it := range pageList(t, h, key, "?"+everywhere+"kendall").Items {
		if it.EventTypeName != "Quarterly Review" || it.EventTypeSlug != "review" {
			t.Errorf("%s is sent as meeting %q (slug %q); want Quarterly Review (review)", it.ID, it.EventTypeName, it.EventTypeSlug)
		}
	}

	// The other member finds their own, and only their own.
	if got := sortedIDs(pageList(t, h, "u2-key", "?"+everywhere+"bill")); got != "b-u2-bill" {
		t.Errorf("the other member's search found [%s]; want only their own b-u2-bill", got)
	}
}

// The date range narrows by the day a meeting starts, in the person's own time zone.
func TestBookingsPage_dateRange(t *testing.T) {
	h, database, key, ownerID := setupWorkspaceWithDB(t)
	_, etID := seedEventTypeHTTP(t, h, key)
	if _, err := database.Exec(`UPDATE users SET iana_timezone = 'Pacific/Auckland' WHERE id = ?`, ownerID); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Now().In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	at := func(id string, t0 time.Time, status string) {
		seedBooking(t, database, id, etID, ownerID, t0.UTC().Format(time.RFC3339), t0.Add(30*time.Minute).UTC().Format(time.RFC3339), status)
	}
	at("b-today-late", today.Add(23*time.Hour), "confirmed")
	at("b-in-6-days", today.AddDate(0, 0, 6).Add(9*time.Hour), "confirmed")
	at("b-in-7-days", today.AddDate(0, 0, 7).Add(9*time.Hour), "confirmed")
	at("b-29-days-ago", today.AddDate(0, 0, -29).Add(time.Hour), "confirmed")
	at("b-30-days-ago", today.AddDate(0, 0, -30).Add(23*time.Hour), "confirmed")
	at("b-yesterday-gone", today.AddDate(0, 0, -1).Add(9*time.Hour), "cancelled")

	all := "show=upcoming,past,cancelled&"
	for _, c := range []struct{ query, want string }{
		{"?" + all + "range=next_7_days", "b-in-6-days,b-today-late"},
		{"?" + all + "range=last_30_days", "b-29-days-ago,b-today-late,b-yesterday-gone"},
		{"?show=cancelled&range=last_30_days", "b-yesterday-gone"},
		{"?" + all + "range=custom&from=" + today.AddDate(0, 0, 6).Format("2006-01-02") + "&to=" + today.AddDate(0, 0, 7).Format("2006-01-02"), "b-in-6-days,b-in-7-days"},
		{"?" + all + "range=custom&to=" + today.AddDate(0, 0, -30).Format("2006-01-02"), "b-30-days-ago"},
		{"?" + all + "range=custom&from=" + today.AddDate(0, 0, 7).Format("2006-01-02"), "b-in-7-days"},
		{"?" + all + "range=custom", "b-29-days-ago,b-30-days-ago,b-in-6-days,b-in-7-days,b-today-late,b-yesterday-gone"},
	} {
		if got := sortedIDs(pageList(t, h, key, c.query)); got != c.want {
			t.Errorf("%s: got [%s]; want [%s]", c.query, got, c.want)
		}
	}
	// This week holds today, whatever day it is.
	week := sortedIDs(pageList(t, h, key, "?"+all+"range=this_week"))
	if !strings.Contains(week, "b-today-late") || strings.Contains(week, "b-in-7-days") || strings.Contains(week, "b-29-days-ago") {
		t.Errorf("this week lists [%s]; want today's booking and nothing a week or more away", week)
	}

	for _, bad := range []string{"?range=next_year", "?range=custom&from=07/12/2026", "?range=custom&from=2026-12-09&to=2026-12-07"} {
		req := authReq(http.MethodGet, "/v1/bookings"+bad, "", key)
		rec := httptest.NewRecorder()
		h.RequireAuth(h.ListBookings)(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d; want 400", bad, rec.Code)
		}
	}
}

// The chips a person chose are saved for that person: any browser they sign in from shows
// the same view, and nobody else can read or change it.
func TestBookingsPage_viewIsSavedPerPerson(t *testing.T) {
	h, database, key, ownerID := setupWorkspaceWithDB(t)
	_, etID := seedEventTypeHTTP(t, h, key)
	member(t, database, "u2", "u2-key", 1) // an admin: a role gives no say over another's view
	seedBooking(t, database, "b-next", etID, ownerID, "2099-03-01T10:00:00Z", "2099-03-01T10:30:00Z", "confirmed")
	seedBooking(t, database, "b-past", etID, ownerID, "2020-03-01T10:00:00Z", "2020-03-01T10:30:00Z", "confirmed")
	seedBooking(t, database, "b-gone", etID, ownerID, "2099-03-02T10:00:00Z", "2099-03-02T10:30:00Z", "cancelled")

	save := func(apiKey, body string) *httptest.ResponseRecorder {
		req := authReq(http.MethodPut, "/v1/bookings/view", body, apiKey)
		rec := httptest.NewRecorder()
		h.RequireAuth(h.NotForSupport(h.SetBookingsView))(rec, req)
		return rec
	}
	view := func(apiKey string) string { return strings.Join(pageList(t, h, apiKey, "?show=saved").View, ",") }

	// Nobody has chosen yet: what is coming, and only that.
	first := pageList(t, h, key, "?show=saved")
	if strings.Join(first.View, ",") != "upcoming" || sortedIDs(first) != "b-next" {
		t.Fatalf("a new person's page shows view %v and [%s]; want upcoming and b-next", first.View, sortedIDs(first))
	}
	// ...with the other chips' numbers there to be seen, cancelled included.
	if first.Counts["past"] != 1 || first.Counts["cancelled"] != 1 {
		t.Errorf("chip numbers %v; want past=1 and cancelled=1", first.Counts)
	}

	// The owner chooses (given in any order); it is there on their next sign-in.
	rec := save(key, `{"view":["cancelled","upcoming"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `["upcoming","cancelled"]`) {
		t.Fatalf("save a view: %d - %s", rec.Code, rec.Body.String())
	}
	again := pageList(t, h, key, "?show=saved")
	if strings.Join(again.View, ",") != "upcoming,cancelled" || sortedIDs(again) != "b-gone,b-next" {
		t.Errorf("after saving, the page shows view %v and [%s]; want upcoming,cancelled and b-gone,b-next", again.View, sortedIDs(again))
	}
	// The saved view is sent with every list, also when the page asks for other chips.
	if got := pageList(t, h, key, "?show=past"); strings.Join(got.View, ",") != "upcoming,cancelled" || sortedIDs(got) != "b-past" {
		t.Errorf("show=past: view %v, [%s]; want the saved view alongside b-past", got.View, sortedIDs(got))
	}

	// A second person still has the usual view; saving theirs changes theirs alone. There
	// is no way to name whose view is saved: the body's extra fields are ignored.
	if got := view("u2-key"); got != "upcoming" {
		t.Errorf("another member's view is %q after the owner chose; want upcoming", got)
	}
	if rec := save("u2-key", `{"view":["past"],"user_id":"`+ownerID+`","id":"`+ownerID+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("the other member saves a view: %d - %s", rec.Code, rec.Body.String())
	}
	if got := view(key); got != "upcoming,cancelled" {
		t.Errorf("the owner's view is %q after another member saved; want it untouched", got)
	}
	if got := view("u2-key"); got != "past" {
		t.Errorf("the other member's view is %q; want past", got)
	}
	var stored string
	if err := database.QueryRow(`SELECT bookings_view FROM users WHERE id = ?`, ownerID).Scan(&stored); err != nil || stored != "upcoming,cancelled" {
		t.Errorf("the owner's stored view is %q (%v); want upcoming,cancelled", stored, err)
	}
	// Nor does the other member's list carry the owner's view or bookings.
	if got := pageList(t, h, "u2-key", "?show=upcoming,past,cancelled"); len(got.Items) != 0 || strings.Join(got.View, ",") != "past" {
		t.Errorf("the other member's list: %d bookings, view %v; want none and their own view", len(got.Items), got.View)
	}

	// Nothing chosen, or a word the page does not know, is refused and changes nothing.
	for _, body := range []string{`{"view":[]}`, `{"view":["upcoming","everything"]}`, `{}`, `not json`} {
		if rec := save(key, body); rec.Code != http.StatusBadRequest {
			t.Errorf("view %s: %d; want 400", body, rec.Code)
		}
	}
	if got := view(key); got != "upcoming,cancelled" {
		t.Errorf("after refused saves the owner's view is %q; want upcoming,cancelled", got)
	}
	// Nobody signed in: nothing saved.
	req := httptest.NewRequest(http.MethodPut, "/v1/bookings/view", strings.NewReader(`{"view":["past"]}`))
	rec = httptest.NewRecorder()
	h.RequireAuth(h.NotForSupport(h.SetBookingsView))(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("saving a view with no sign-in: %d; want 401", rec.Code)
	}

	// A stored value the page does not understand can never empty the list.
	if _, err := database.Exec(`UPDATE users SET bookings_view = 'nonsense, ,past ,past' WHERE id = ?`, ownerID); err != nil {
		t.Fatal(err)
	}
	if got := view(key); got != "past" {
		t.Errorf("a stored 'nonsense, ,past ,past' reads as %q; want past", got)
	}
	if _, err := database.Exec(`UPDATE users SET bookings_view = 'nonsense' WHERE id = ?`, ownerID); err != nil {
		t.Fatal(err)
	}
	if got := view(key); got != "upcoming" {
		t.Errorf("a stored 'nonsense' reads as %q; want the usual upcoming", got)
	}
}

// A person's bookings are their own. An admin and the account's owner get, for another
// member's booking, exactly what a member with no part in it gets: it is not in their
// list, and cancelling it, moving it and reading its answers are all "not found". The
// booking stays as it was.
func TestBookingsPage_adminAndOwnerCannotTouchAnotherMembersBooking(t *testing.T) {
	h, database, ownerKey, _ := setupWorkspaceWithDB(t)
	member(t, database, "u-host", "host-key", 0)
	member(t, database, "u-admin", "admin-key", 1)
	member(t, database, "u-bystander", "bystander-key", 0)
	if _, err := database.Exec(`INSERT INTO event_types (id,user_id,slug,name,duration_minutes) VALUES ('et1','u-host','hosts-type','Intro',30)`); err != nil {
		t.Fatal(err)
	}
	seedBooking(t, database, "b-theirs", "et1", "u-host", "2099-01-01T10:00:00Z", "2099-01-01T10:30:00Z", "confirmed")
	seedGuest(t, database, "b-theirs", "Alice Guest", "alice@example.com")

	type answer struct {
		code int
		body string
	}
	call := func(key string, fn http.HandlerFunc, method, path, body string) answer {
		req := authReq(method, path, body, key)
		req.SetPathValue("id", "b-theirs")
		rec := httptest.NewRecorder()
		h.RequireAuth(fn)(rec, req)
		return answer{rec.Code, strings.TrimSpace(rec.Body.String())}
	}
	attempts := []struct {
		what         string
		fn           http.HandlerFunc
		method, path string
		body         string
	}{
		{"cancel", h.CancelBooking, http.MethodPost, "/v1/bookings/b-theirs/cancel", `{}`},
		{"move", h.RescheduleBooking, http.MethodPatch, "/v1/bookings/b-theirs/reschedule", `{"start_at":"2099-01-02T10:00:00Z"}`},
		{"read the answers of", h.GetBookingAnswers, http.MethodGet, "/v1/bookings/b-theirs/answers", ""},
	}

	for _, who := range []struct{ name, key string }{
		{"the account's owner", ownerKey},
		{"an admin", "admin-key"},
	} {
		for _, q := range []string{"", "?scope=all", "?show=upcoming,past,cancelled", "?scope=all&show=upcoming,past,cancelled&q=alice", "?host=u-host", "?status=confirmed"} {
			if got := pageList(t, h, who.key, q); len(got.Items) != 0 || got.Total != 0 {
				t.Errorf("%s sees %v (total %d) at GET /v1/bookings%s; want nothing of another member's", who.name, pageIDs(got), got.Total, q)
			}
			if got := pageList(t, h, who.key, q); got.Counts["upcoming"] != 0 {
				t.Errorf("%s is told %v at GET /v1/bookings%s; the numbers must not count another member's bookings", who.name, got.Counts, q)
			}
		}
		for _, a := range attempts {
			got := call(who.key, a.fn, a.method, a.path, a.body)
			same := call("bystander-key", a.fn, a.method, a.path, a.body)
			if got.code != http.StatusNotFound {
				t.Errorf("%s tries to %s another member's booking: %d - %s; want 404", who.name, a.what, got.code, got.body)
			}
			if got != same {
				t.Errorf("%s tries to %s another member's booking and gets %v; a member with no part in it gets %v. They must be the same", who.name, a.what, got, same)
			}
		}
	}

	var status, start string
	if err := database.QueryRow(`SELECT status, start_at FROM bookings WHERE id = 'b-theirs'`).Scan(&status, &start); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" || start != "2099-01-01T10:00:00Z" {
		t.Errorf("after every attempt the booking is %s at %s; want it untouched", status, start)
	}

	// Its host still can: it is theirs.
	if got := pageList(t, h, "host-key", "?show=upcoming"); sortedIDs(got) != "b-theirs" {
		t.Errorf("the host's own list: [%s]; want b-theirs", sortedIDs(got))
	}
	if got := call("host-key", h.GetBookingAnswers, http.MethodGet, "/v1/bookings/b-theirs/answers", ""); got.code != http.StatusOK {
		t.Errorf("the host reads their booking's answers: %d - %s", got.code, got.body)
	}
	if got := call("host-key", h.CancelBooking, http.MethodPost, "/v1/bookings/b-theirs/cancel", `{}`); got.code != http.StatusOK {
		t.Errorf("the host cancels their own booking: %d - %s", got.code, got.body)
	}
	if got := pageList(t, h, "host-key", "?show=cancelled"); sortedIDs(got) != "b-theirs" || got.Items[0].Group != "cancelled" {
		t.Errorf("once cancelled it is under Cancelled for its host: [%s]", sortedIDs(got))
	}
}

// Archiving a member is the one place an admin still resolves someone else's meetings,
// through routes that name the member: a meeting they host that has not ended, and
// nothing else.
func TestCancelUserUpcomingBooking_onlyTheDepartingMembersUpcomingMeetings(t *testing.T) {
	h, database, ownerKey, ownerID := setupWorkspaceWithDB(t)
	member(t, database, "u2", "u2-key", 0)
	member(t, database, "u3", "u3-key", 0)
	if _, err := database.Exec(`INSERT INTO event_types (id,user_id,slug,name,duration_minutes) VALUES ('et1','u2','et-slug','Intro',30)`); err != nil {
		t.Fatal(err)
	}
	seedBooking(t, database, "b-next", "et1", "u2", "2099-01-01T10:00:00Z", "2099-01-01T10:30:00Z", "confirmed")
	seedBooking(t, database, "b-over", "et1", "u2", "2000-01-01T10:00:00Z", "2000-01-01T10:30:00Z", "confirmed")
	seedBooking(t, database, "b-u3", "et1", "u3", "2099-02-01T10:00:00Z", "2099-02-01T10:30:00Z", "confirmed")
	seedBooking(t, database, "b-owners", "et1", ownerID, "2099-03-01T10:00:00Z", "2099-03-01T10:30:00Z", "confirmed")

	try := func(key, userID, bookingID string) int {
		req := authReq(http.MethodPost, "/v1/users/"+userID+"/upcoming-bookings/"+bookingID+"/cancel", `{}`, key)
		req.SetPathValue("id", userID)
		req.SetPathValue("bookingId", bookingID)
		rec := httptest.NewRecorder()
		h.RequireAuth(h.CancelUserUpcomingBooking)(rec, req)
		return rec.Code
	}
	status := func(id string) string {
		var s string
		if err := database.QueryRow(`SELECT status FROM bookings WHERE id = ?`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	if got := try("u3-key", "u2", "b-next"); got != http.StatusForbidden {
		t.Errorf("a member uses the archiving route: %d; want 403", got)
	}
	if got := try(ownerKey, "u2", "b-u3"); got != http.StatusNotFound {
		t.Errorf("a booking the named member does not host: %d; want 404", got)
	}
	if got := try(ownerKey, "u2", "b-over"); got != http.StatusNotFound {
		t.Errorf("a meeting that is over: %d; want 404", got)
	}
	if got := try(ownerKey, "u2", "no-such-booking"); got != http.StatusNotFound {
		t.Errorf("no such booking: %d; want 404", got)
	}
	for _, id := range []string{"b-next", "b-over", "b-u3", "b-owners"} {
		if status(id) != "confirmed" {
			t.Errorf("%s is %s after the refused attempts; want confirmed", id, status(id))
		}
	}
	if got := try(ownerKey, "u2", "b-next"); got != http.StatusOK {
		t.Errorf("the departing member's upcoming meeting: %d; want 200", got)
	}
	if status("b-next") != "cancelled" {
		t.Errorf("b-next is %s; want cancelled", status("b-next"))
	}
	if got := try(ownerKey, "u2", "b-next"); got != http.StatusConflict {
		t.Errorf("cancelling it twice: %d; want 409", got)
	}
}
