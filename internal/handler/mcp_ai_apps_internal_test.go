package handler

// What the first test in the real Claude and ChatGPT apps found (1.55.1, Maya's list of
// 2026-12-07): blank cards, a surname asked for, a one-hour request drawn as 30 minutes, a
// busy day dropped from a link without a word, and recorded-call notes offered while video
// is off.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/slots"
)

// The card draws by the tool's name, which an app may not pass it: every result names its
// tool in _meta, refusals included.
func TestMCPCards_everyResultNamesItsTool(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectCardApp(t, f.h)
	made := callRaw(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00"))
	var link createPersonalLinkOut
	structured(t, made, &link)
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"check_personal_link_offer", offerArgs(3, "09:00", "11:00")},
		{"list_personal_links", nil},
		{"get_personal_link", map[string]any{"link_id": link.LinkID}},
		{"show_calendar", map[string]any{"date": date(3)}},
		{"list_event_types", nil},
		{"cancel_personal_link", map[string]any{"link_id": link.LinkID}},
		{"cancel_personal_link", map[string]any{"link_id": link.LinkID}}, // a refusal
	}
	if got, _ := made.Meta[toolMeta].(string); got != "create_personal_link" {
		t.Errorf("create_personal_link: _meta names %q", got)
	}
	for _, c := range calls {
		res := callRaw(t, cs, c.tool, c.args)
		if got, _ := res.Meta[toolMeta].(string); got != c.tool {
			t.Errorf("%s (error %v): _meta names %q, so the card may not know what to draw", c.tool, res.IsError, got)
		}
	}
}

// Nothing about recordings is offered while BookMeet's own video is not.
func TestMCPTools_noRecordedCallToolsWhileVideoIsOff(t *testing.T) {
	f := newOwnerFixture(t)
	for _, tool := range listAllTools(t, connectCardApp(t, f.h)) {
		if tool.Name == "get_meeting_notes" || tool.Name == "get_transcript" {
			t.Errorf("%s is offered while video is off", tool.Name)
		}
	}
	for _, word := range []string{"get_meeting_notes", "get_transcript", "recorded call"} {
		if strings.Contains(mcpInstructions, word) {
			t.Errorf("the instructions mention %q while video is off", word)
		}
	}
	f.h.SetBuiltInVideoOffered(true)
	n := 0
	for _, tool := range listAllTools(t, connectCardApp(t, f.h)) {
		if tool.Name == "get_meeting_notes" || tool.Name == "get_transcript" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("with video on, %d of the two recorded-call tools are offered", n)
	}
}

// The cancel tools carry destructiveHint on the wire, which is what an app reads to ask
// before running them.
func TestMCPTools_cancelIsMarkedDestructiveOnTheWire(t *testing.T) {
	f := newOwnerFixture(t)
	for _, tool := range listAllTools(t, connectCardApp(t, f.h)) {
		if !strings.HasPrefix(tool.Name, "cancel_") {
			continue
		}
		blob, _ := json.Marshal(tool)
		if !strings.Contains(string(blob), `"destructiveHint":true`) || !strings.Contains(tool.Description, "Ask the owner") {
			t.Errorf("%s: %s", tool.Name, blob)
		}
	}
}

// A first name is enough, and with no name at all a card app gets the offer with its name
// box: no link is made until the owner types one and taps.
func TestMCPLinks_aFirstNameIsEnough(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectCardApp(t, f.h)
	a := offerArgs(3, "09:00", "11:00")
	a["guest_name"] = "Alex"
	var made createPersonalLinkOut
	if res := callRaw(t, cs, "create_personal_link", a); res.IsError {
		t.Fatalf("a first name was refused: %+v", res.Content)
	} else {
		structured(t, res, &made)
	}
	before := f.count(t, `SELECT COUNT(*) FROM personal_links`)
	delete(a, "guest_name")
	res := callRaw(t, cs, "create_personal_link", a)
	var waiting createPersonalLinkOut
	structured(t, res, &waiting)
	if res.IsError || waiting.URL != "" || waiting.Offer == nil || !waiting.Offer.CanCreate || waiting.Offer.GuestName != "" {
		t.Errorf("no name on a card app = %+v (error %v); want the offer, ready for the owner's tap", waiting, res.IsError)
	}
	if after := f.count(t, `SELECT COUNT(*) FROM personal_links`); after != before {
		t.Error("a link was made with no name")
	}
	// A text-only app is asked for the name instead.
	if msg := toolError(t, connectMCPInternal(t, f.h), "create_personal_link", a); !strings.Contains(msg, "first name is enough") {
		t.Errorf("text app, no name: %s", msg)
	}
	// A change keeps the guest without being told the name again.
	change := offerArgs(3, "13:00", "15:00")
	delete(change, "guest_name")
	change["replaces_link_id"] = made.LinkID
	res = callRaw(t, cs, "create_personal_link", change)
	var changed createPersonalLinkOut
	structured(t, res, &changed)
	if res.IsError || !changed.Replaced || changed.Offer == nil || changed.Offer.GuestName != "Alex" {
		t.Errorf("change with no name = %+v (error %v)", changed, res.IsError)
	}
}

// "A one-hour link" picks the owner's one-hour type, and the offer says which, with the
// guest, so the card shows what was asked even when the app did not pass it the arguments.
func TestMCPLinks_aLengthPicksThatMeetingType(t *testing.T) {
	f := newOwnerFixture(t)
	if rec := f.createEventType(t, "hour", "calendar"); rec.Code != http.StatusCreated {
		t.Fatalf("create event type: %d", rec.Code)
	}
	if _, err := f.h.db.Exec(`UPDATE event_types SET name = '1hr Meeting', duration_minutes = 60 WHERE slug = 'hour'`); err != nil {
		t.Fatal(err)
	}
	cs := connectCardApp(t, f.h)
	a := offerArgs(3, "09:00", "11:00")
	delete(a, "event_type")
	a["duration_minutes"] = 60
	var got mcpOfferCheck
	structured(t, callRaw(t, cs, "check_personal_link_offer", a), &got)
	if got.EventType != "hour" || got.Minutes != 60 || got.Meeting != "1hr Meeting" || got.GuestName != "Ann Agent" || got.Topic != "the budget" {
		t.Errorf("one hour = %+v", got)
	}
	a["duration_minutes"] = 45
	res := callRaw(t, cs, "check_personal_link_offer", a)
	if owner, _ := res.Meta[ownerTextMeta].(string); !res.IsError || !strings.Contains(owner, "no 45-minute meeting type") {
		t.Errorf("no type of that length = error %v, owner %q", res.IsError, owner)
	}
}

// A day with nothing in it is never dropped without the owner knowing: a card app gets the
// offer to tap, a text app a refusal naming the day, and accept_empty_windows (the card's
// tap, or an agent after asking) goes ahead. The same for a change.
func TestMCPLinks_aDayWithNothingIsNeverDroppedQuietly(t *testing.T) {
	f := newOwnerFixture(t)
	d4, _ := time.Parse("2006-01-02", date(4))
	f.cal.mu.Lock()
	f.cal.busy = []slots.Interval{{Start: d4.Add(8 * time.Hour), End: d4.Add(12 * time.Hour)}}
	f.cal.mu.Unlock()
	a := offerArgs(3, "09:00", "11:00")
	a["windows"] = []map[string]string{{"date": date(3), "start": "09:00", "end": "11:00"}, {"date": date(4), "start": "09:00", "end": "11:00"}}
	cs := connectCardApp(t, f.h)
	before := f.count(t, `SELECT COUNT(*) FROM personal_links`)

	res := callRaw(t, cs, "create_personal_link", a)
	var waiting createPersonalLinkOut
	structured(t, res, &waiting)
	if res.IsError || waiting.URL != "" || waiting.Offer == nil || !waiting.Offer.CanCreate || !strings.Contains(waiting.Offer.OwnerNote, "Nothing can be booked on") {
		t.Errorf("card app, a busy day = %+v (error %v)", waiting, res.IsError)
	}
	if msg := toolError(t, connectMCPInternal(t, f.h), "create_personal_link", a); !strings.Contains(msg, "accept_empty_windows") {
		t.Errorf("text app, a busy day: %s", msg)
	}
	if after := f.count(t, `SELECT COUNT(*) FROM personal_links`); after != before {
		t.Fatal("a link was made with a busy day and no yes")
	}

	a["accept_empty_windows"] = true
	var made createPersonalLinkOut
	structured(t, callRaw(t, cs, "create_personal_link", a), &made)
	if made.URL == "" {
		t.Fatalf("the owner's go-ahead made no link: %+v", made)
	}

	// Moving the link onto the busy day is held the same way.
	change := offerArgs(4, "09:00", "11:00")
	change["windows"] = []map[string]string{{"date": date(3), "start": "13:00", "end": "15:00"}, {"date": date(4), "start": "09:00", "end": "11:00"}}
	change["replaces_link_id"] = made.LinkID
	var held createPersonalLinkOut
	structured(t, callRaw(t, cs, "create_personal_link", change), &held)
	if held.Replaced || held.URL != "" || held.Offer == nil || !strings.Contains(held.Offer.OwnerNote, "Save changes") {
		t.Errorf("a change onto a busy day = %+v", held)
	}
	var l struct{ Windows []mcpTimeSpan }
	structured(t, callRaw(t, cs, "get_personal_link", map[string]any{"link_id": made.LinkID}), &l)
	if len(l.Windows) != 2 || l.Windows[0].From != "09:00" {
		t.Errorf("the link changed without the owner's yes: %+v", l.Windows)
	}
}

// A change keeps the link's place (Maya's rerun of 1.55.1): the card and an agent that says
// nothing about the place get the same place back, without a new search or a "which place?",
// and only remove_place takes it off.
func TestMCPLinks_aChangeKeepsThePlace(t *testing.T) {
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`UPDATE event_types SET allow_in_person = 1 WHERE id = ?`, f.etID); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOOKMEET_GOOGLE_PLACES_KEY", "test-key")
	const cafe = "Equator Coffee, 2 Miller Ave, Mill Valley"
	searches := 0
	old := searchPlaces
	searchPlaces = func(context.Context, string, string) ([]string, error) {
		searches++
		return []string{cafe, "Equator Coffee, 244 CA-1, Mill Valley"}, nil
	}
	t.Cleanup(func() { searchPlaces = old })
	cs := connectCardApp(t, f.h)
	a := offerArgs(3, "09:00", "11:00")
	a["place_query"], a["place"] = "Equator Coffee Mill Valley", cafe
	var made createPersonalLinkOut
	structured(t, callRaw(t, cs, "create_personal_link", a), &made)
	if made.URL == "" || made.Offer.Place != cafe {
		t.Fatalf("made = %+v", made)
	}
	searches = 0
	move := func(extra map[string]any) createPersonalLinkOut {
		t.Helper()
		c := offerArgs(3, "13:00", "15:00")
		c["replaces_link_id"] = made.LinkID
		for k, v := range extra {
			c[k] = v
		}
		var out createPersonalLinkOut
		structured(t, callRaw(t, cs, "create_personal_link", c), &out)
		return out
	}
	for name, extra := range map[string]map[string]any{
		"an agent says nothing about the place": nil,
		"the card sends the link's own place":   {"place_query": cafe, "place": cafe},
	} {
		got := move(extra)
		if !got.Replaced || got.Offer.Place != cafe || len(got.Offer.PlaceOptions) != 0 {
			t.Errorf("%s: %+v", name, got.Offer)
		}
	}
	if searches != 0 {
		t.Errorf("the place was looked up again %d times", searches)
	}
	if got := move(map[string]any{"remove_place": true}); !got.Replaced || got.Offer.Place != "" {
		t.Errorf("remove_place: %+v", got.Offer)
	}
}
