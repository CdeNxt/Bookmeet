package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/personallink"
)

// linkPageFixture is an owner with two meeting types, intro (30 minutes) and deep (60), and
// one personal link for Bill that names no type. It offers two windows three days out:
// 17:00 to 18:00 and 20:00 to 20:30 UTC.
type linkPageFixture struct {
	*ownerFixture
	link  *personallink.Link
	token string
	day   time.Time
}

func newLinkPageFixture(t *testing.T, allTypes bool) *linkPageFixture {
	t.Helper()
	f := &linkPageFixture{ownerFixture: newOwnerFixture(t)}
	if rec := f.do(t, f.h.CreateEventType, http.MethodPost, "/v1/event-types",
		`{"slug":"deep","name":"Deep dive","duration_minutes":60,"location_type":"phone","location_value":"+31 20 000 0000","max_active_bookings":0,"max_future_days":0,"invite_delivery":"calendar"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create deep: %d - %s", rec.Code, rec.Body.String())
	}
	f.day, _ = time.Parse("2006-01-02", date(3))
	var err error
	f.link, f.token, err = f.h.personalLinks().Create(context.Background(), personallink.CreateParams{
		UserID: f.userID, EventTypeID: f.etID, AllTypes: allTypes, GuestName: "Bill Mathers", GuestEmail: "bill@example.com",
		Windows: []personallink.Window{
			{Start: f.day.Add(17 * time.Hour), End: f.day.Add(18 * time.Hour)},
			{Start: f.day.Add(20 * time.Hour), End: f.day.Add(20*time.Hour + 30*time.Minute)},
		},
	})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	return f
}

func (f *linkPageFixture) at(hour, minute int) time.Time {
	return f.day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

// call runs a link handler with the path values the router would set.
func (f *linkPageFixture) call(fn http.HandlerFunc, method, body string, values map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/i/x?tz=UTC", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if values["token"] == "" {
		req.SetPathValue("token", f.token)
	}
	for k, v := range values {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	fn(rec, req)
	return rec
}

func (f *linkPageFixture) starts(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("slots: %d - %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Slots []struct {
			Start string `json:"start"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, s := range out.Slots {
		at, _ := time.Parse(time.RFC3339, s.Start)
		got = append(got, at.UTC().Format("15:04"))
	}
	return got
}

func (f *linkPageFixture) book(slug string, at time.Time) *httptest.ResponseRecorder {
	return f.call(f.h.LinkBook, http.MethodPost, fmt.Sprintf(
		`{"event_type_slug":%q,"start_at":%q,"name":"Bill Mathers","email":"bill@example.com","timezone":"UTC"}`,
		slug, at.Format(time.RFC3339)), nil)
}

func (f *linkPageFixture) bookedID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusCreated {
		t.Fatalf("book: %d - %s", rec.Code, rec.Body.String())
	}
	var b struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.ID == "" {
		t.Fatalf("decode booking: %v", err)
	}
	return b.ID
}

func (f *linkPageFixture) key(t *testing.T, bookingID string) string {
	t.Helper()
	k, err := f.h.bookingSvc.IssueManageToken(context.Background(), bookingID)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// A link that names no type offers every type, each only where it fits the link's windows.
func TestLinkPage_everyTypeOnlyWhereItFits(t *testing.T) {
	f := newLinkPageFixture(t, true)

	page := f.call(f.h.LinkPage, http.MethodGet, "", nil)
	if page.Code != http.StatusOK {
		t.Fatalf("link page: %d", page.Code)
	}
	for _, want := range []string{"/i/" + f.token + "/t/intro", "/i/" + f.token + "/t/deep", "Deep dive"} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("the type picker does not show %q", want)
		}
	}

	intro := f.starts(t, f.call(f.h.LinkSlots, http.MethodGet, "", map[string]string{"slug": "intro"}))
	if got, want := strings.Join(intro, " "), "17:00 17:30 20:00"; got != want {
		t.Errorf("the 30-minute type starts at %q; want %q", got, want)
	}
	deep := f.starts(t, f.call(f.h.LinkSlots, http.MethodGet, "", map[string]string{"slug": "deep"}))
	if got, want := strings.Join(deep, " "), "17:00"; got != want {
		t.Errorf("the 60-minute type starts at %q; want %q: it fits the first window once and the second not at all", got, want)
	}

	// The booking page is the standard one, asking the link for its times.
	typed := f.call(f.h.LinkTypePage, http.MethodGet, "", map[string]string{"slug": "deep"})
	for _, want := range []string{`"/i/` + f.token + `/t/deep/slots"`, `"/i/` + f.token + `/book"`, `value="Bill Mathers"`, `value="bill@example.com"`} {
		if !strings.Contains(typed.Body.String(), want) {
			t.Errorf("the link's booking page does not carry %s", want)
		}
	}
	if strings.Contains(typed.Body.String(), "/v1/event-types/deep/slots") {
		t.Error("the link's booking page still asks for the type's full availability")
	}

	// A time outside the windows does not book, whatever the page was told.
	if rec := f.book("intro", f.at(19, 0)); rec.Code != http.StatusConflict {
		t.Errorf("a time outside the link's windows: %d - %s; want 409", rec.Code, rec.Body.String())
	}
	if rec := f.book("deep", f.at(20, 0)); rec.Code != http.StatusConflict {
		t.Errorf("a 60-minute meeting in the 30-minute window: %d; want 409", rec.Code)
	}
}

// A link made before 1.28 names one type: it opens that type's booking page, with its own
// times, at the address the guest already has.
func TestLinkPage_aLinkForOneTypeOpensItsBookingPage(t *testing.T) {
	f := newLinkPageFixture(t, false)
	page := f.call(f.h.LinkPage, http.MethodGet, "", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `"/i/`+f.token+`/t/intro/slots"`) {
		t.Fatalf("link page: %d; want the intro booking page limited to the link", page.Code)
	}
	if rec := f.call(f.h.LinkSlots, http.MethodGet, "", map[string]string{"slug": "deep"}); rec.Code != http.StatusNotFound {
		t.Errorf("a type the link is not for: %d; want 404", rec.Code)
	}
	if rec := f.book("deep", f.at(17, 0)); rec.Code != http.StatusNotFound {
		t.Errorf("booking a type the link is not for: %d; want 404", rec.Code)
	}
}

// One booking at a time: a second is refused, and after a cancel the link books again.
func TestLinkPage_oneBookingAtATime(t *testing.T) {
	f := newLinkPageFixture(t, true)
	id := f.bookedID(t, f.book("intro", f.at(17, 0)))

	if rec := f.book("intro", f.at(17, 30)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a second booking on the link: %d - %s; want 422", rec.Code, rec.Body.String())
	}
	page := f.call(f.h.LinkPage, http.MethodGet, "", nil)
	if !strings.Contains(page.Body.String(), "already been used to book") || strings.Contains(page.Body.String(), "/t/intro") {
		t.Error("the plain link after a booking should say it is booked and offer nothing")
	}
	if got := f.starts(t, f.call(f.h.LinkSlots, http.MethodGet, "", map[string]string{"slug": "intro"})); len(got) != 0 {
		t.Errorf("a used link still lists times: %v", got)
	}

	// Cancelled with the key, the link is open again while it lasts.
	key := f.key(t, id)
	req := httptest.NewRequest(http.MethodPost, "/manage/x/cancel", strings.NewReader(`{}`))
	req.SetPathValue("token", key)
	rec := httptest.NewRecorder()
	f.h.CancelByToken(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d - %s", rec.Code, rec.Body.String())
	}
	if page := f.call(f.h.LinkPage, http.MethodGet, "", nil); !strings.Contains(page.Body.String(), "/t/intro") {
		t.Fatal("after the booking was cancelled the link should offer its types again")
	}
	f.bookedID(t, f.book("deep", f.at(17, 0)))
}

// The booking's address is the link plus a key. The plain link cannot open, move or cancel
// the booking; the keyed one can, and only within the link's times.
func TestLinkPage_theKeyManagesTheBookingWithinTheLinksTimes(t *testing.T) {
	f := newLinkPageFixture(t, true)
	ctx := context.Background()
	id := f.bookedID(t, f.book("intro", f.at(17, 0)))
	key := f.key(t, id)

	// The invitation carries the keyed address, not the bare manage page.
	deadline := time.Now().Add(3 * time.Second)
	var description string
	for time.Now().Before(deadline) && description == "" {
		for _, e := range f.cal.events() {
			description = e.Description
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(description, "/i/"+f.token+"/k/") || strings.Contains(description, "/manage/") {
		t.Errorf("the invitation's manage address is not the link plus a key:\n%s", description)
	}

	keyed := map[string]string{"key": key}
	page := f.call(f.h.LinkManagePage, http.MethodGet, "", keyed)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `"/i/`+f.token+`/k/`+key+`/slots"`) {
		t.Fatalf("keyed page: %d; want the manage page asking the link for times", page.Code)
	}
	if got := strings.Join(f.starts(t, f.call(f.h.LinkManageSlots, http.MethodGet, "", keyed)), " "); got != "17:30 20:00" {
		t.Errorf("times the booking can move to: %q; want the link's other starts", got)
	}

	// A wrong key, and another booking's real key, both fail without saying which half was wrong.
	for name, bad := range map[string]string{"wrong key": strings.Repeat("0", len(key)), "empty key": ""} {
		rec := f.call(f.h.LinkManagePage, http.MethodGet, "", map[string]string{"key": bad})
		if !strings.Contains(rec.Body.String(), "Link expired or invalid") {
			t.Errorf("%s: the page opened", name)
		}
		if rec := f.call(f.h.LinkManageSlots, http.MethodGet, "", map[string]string{"key": bad}); rec.Code != http.StatusNotFound {
			t.Errorf("%s: slots answered %d", name, rec.Code)
		}
	}
	_, tok2, err := f.h.personalLinks().Create(ctx, personallink.CreateParams{
		UserID: f.userID, EventTypeID: f.etID, GuestName: "Ann",
		Windows: []personallink.Window{{Start: f.at(22, 0), End: f.at(23, 0)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec := f.call(f.h.LinkManagePage, http.MethodGet, "", map[string]string{"token": tok2, "key": key}); !strings.Contains(rec.Body.String(), "Link expired or invalid") {
		t.Error("a key opened a booking through a link it was not made on")
	}

	move := func(at time.Time) int {
		req := httptest.NewRequest(http.MethodPost, "/manage/x/reschedule", strings.NewReader(fmt.Sprintf(`{"start_at":%q}`, at.Format(time.RFC3339))))
		req.SetPathValue("token", key)
		rec := httptest.NewRecorder()
		f.h.RescheduleByToken(rec, req)
		return rec.Code
	}
	if code := move(f.at(21, 0)); code != http.StatusConflict {
		t.Errorf("moving outside the link's times: %d; want 409", code)
	}
	if code := move(f.at(17, 30)); code != http.StatusOK {
		t.Fatalf("moving within the link's times: %d; want 200", code)
	}
	if b, _ := f.h.bookingSvc.Get(ctx, id); !b.StartAt.Equal(f.at(17, 30)) {
		t.Errorf("the booking is at %s; want 17:30", b.StartAt)
	}

	// The bare manage address with the key leads back to the link's own page.
	req := httptest.NewRequest(http.MethodGet, "/manage/"+key, nil)
	req.SetPathValue("token", key)
	rec := httptest.NewRecorder()
	f.h.ManagePage(rec, req)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/i/"+f.token+"/k/") {
		t.Errorf("bare manage page for a link's booking: %d to %q; want a redirect to the keyed link", rec.Code, rec.Header().Get("Location"))
	}
}

// A link whose meeting type is gone says it has changed, and never falls back to showing
// the owner's availability.
func TestLinkPage_aLinkThatCannotBeReadOffersNothing(t *testing.T) {
	f := newLinkPageFixture(t, false)
	if _, err := f.h.db.Exec(`UPDATE event_types SET is_active = 0 WHERE id = ?`, f.etID); err != nil {
		t.Fatal(err)
	}
	page := f.call(f.h.LinkPage, http.MethodGet, "", nil)
	body := page.Body.String()
	if !strings.Contains(body, "This link has changed") || !strings.Contains(body, "Jeroen Host") {
		t.Errorf("want the changed notice naming the owner; got %d", page.Code)
	}
	if strings.Contains(body, "/slots") || strings.Contains(body, "/book/") {
		t.Error("the notice page links to availability")
	}
	if got := f.starts(t, f.call(f.h.LinkSlots, http.MethodGet, "", map[string]string{"slug": "intro"})); len(got) != 0 {
		t.Errorf("a link that cannot be read lists times: %v", got)
	}
	if rec := f.book("intro", f.at(17, 0)); rec.Code == http.StatusCreated {
		t.Error("a link that cannot be read took a booking")
	}

	// Unknown links are a plain 404.
	if rec := f.call(f.h.LinkPage, http.MethodGet, "", map[string]string{"token": "nope"}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown link: %d; want 404", rec.Code)
	}
}

// Changing a link's times keeps its address, also after it has been used: the booking
// stands and can then move within the new times.
func TestLinkPage_changingTimesKeepsTheAddressEvenAfterBooking(t *testing.T) {
	f := newLinkPageFixture(t, true)
	ctx := context.Background()
	id := f.bookedID(t, f.book("intro", f.at(17, 0)))

	changed, token, err := f.h.changeLink(ctx, f.userID, f.link.ID, personallink.CreateParams{
		EventTypeID: f.etID, AllTypes: true, GuestName: "Bill Mathers",
		Windows: []personallink.Window{{Start: f.at(21, 0), End: f.at(22, 0)}},
	})
	if err != nil {
		t.Fatalf("change: %v", err)
	}
	if token != f.token || changed.ID != f.link.ID || changed.Status != personallink.StatusBooked || changed.BookingID != id {
		t.Fatalf("after the change: token same=%v, link %+v; want the same address, still pointing at its booking", token == f.token, changed)
	}
	if changed.GuestEmail != "bill@example.com" {
		t.Errorf("the guest's email was lost in the change: %q", changed.GuestEmail)
	}
	keyed := map[string]string{"key": f.key(t, id)}
	if got := strings.Join(f.starts(t, f.call(f.h.LinkManageSlots, http.MethodGet, "", keyed)), " "); got != "21:00 21:30" {
		t.Errorf("times the booking can move to after the change: %q; want the new window's", got)
	}
}
