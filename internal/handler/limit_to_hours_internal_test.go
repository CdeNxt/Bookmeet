package handler

import (
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/slots"
)

// aWeekday is how many days from now the next Wednesday at least five days out is, and
// daysToSaturday the Saturday after it: one day the owner works, one they do not.
func aWeekday() (wednesday, saturday int) {
	for d := 5; ; d++ {
		if time.Now().UTC().AddDate(0, 0, d).Weekday() == time.Wednesday {
			return d, d + 3
		}
	}
}

// "Limit to available hours" for an agent: BookMeet trims the windows to the owner's hours
// through the availability engine, leaves out a stretch with nothing inside, and the link
// then needs no approval. The agent passes a flag; it never trims a time itself.
func TestMCPAssistant_onlyInsideMyHoursTrimsTheOffer(t *testing.T) {
	f := newOwnerFixture(t)
	f.workWeek(t)
	wed, sat := aWeekday()
	cs := connectCardApp(t, f.h)
	windows := []map[string]any{
		{"date": date(wed), "start": "07:00", "end": "19:00"},
		{"date": date(sat), "start": "10:00", "end": "12:00"},
	}

	var asked mcpOfferCheck
	structured(t, callRaw(t, cs, "check_personal_link_offer", map[string]any{"event_type": "intro", "windows": windows}), &asked)
	if !asked.NeedsOwner || asked.CanCreate || asked.Limited {
		t.Fatalf("as asked, the offer should need the owner: %+v", asked)
	}

	var limited mcpOfferCheck
	structured(t, callRaw(t, cs, "check_personal_link_offer", map[string]any{"event_type": "intro", "windows": windows, "only_inside_my_hours": true}), &limited)
	if !limited.Limited || limited.NeedsOwner || !limited.CanCreate {
		t.Fatalf("limited, the offer should need nothing: %+v", limited)
	}
	if len(limited.Windows) != 1 || limited.Windows[0].Date != date(wed) || limited.Windows[0].From != "09:00" || limited.Windows[0].To != "17:00" || limited.Windows[0].Verdict != "open" {
		t.Fatalf("the windows are not trimmed to 9 to 5 on the working day: %+v", limited.Windows)
	}
	if len(limited.LeftOut) != 1 || !strings.Contains(limited.LeftOut[0], "Sat") {
		t.Fatalf("the Saturday is not reported as left out: %+v", limited.LeftOut)
	}

	// Creating with the flag makes the link straight away, with the trimmed times only.
	res := callRaw(t, cs, "create_personal_link", map[string]any{"event_type": "intro", "guest_name": "Ann Agent", "windows": windows, "only_inside_my_hours": true})
	var made createPersonalLinkOut
	structured(t, res, &made)
	if made.LinkID == "" || made.Approval != nil {
		t.Fatalf("the limited link was not made outright: %+v", made)
	}
	var one getPersonalLinkOut
	structured(t, callRaw(t, cs, "get_personal_link", map[string]any{"link_id": made.LinkID}), &one)
	if len(one.Windows) != 1 || one.Windows[0].From != "09:00" || one.Windows[0].To != "17:00" {
		t.Fatalf("the link's windows: %+v", one.Windows)
	}

	// Nothing inside the owner's hours at all: refused in words, nothing made.
	weekend := []map[string]any{{"date": date(sat), "start": "10:00", "end": "12:00"}}
	if msg := toolError(t, cs, "create_personal_link", map[string]any{"event_type": "intro", "guest_name": "Bo", "windows": weekend, "only_inside_my_hours": true}); !strings.Contains(msg, "none of those times are inside") {
		t.Fatalf("a weekend-only limited offer: %s", msg)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 1 {
		t.Fatalf("%d links; want 1", n)
	}
}

// Something on the owner's calendar splits a limited window around it: the engine's free
// times decide, not the clock.
func TestMCPAssistant_onlyInsideMyHoursGoesAroundBusyTimes(t *testing.T) {
	f := newOwnerFixture(t)
	f.workWeek(t)
	wed, _ := aWeekday()
	day, _ := time.Parse("2006-01-02", date(wed))
	f.cal.mu.Lock()
	f.cal.busy = []slots.Interval{{Start: day.Add(12 * time.Hour), End: day.Add(13 * time.Hour)}}
	f.cal.mu.Unlock()

	var limited mcpOfferCheck
	structured(t, callRaw(t, connectCardApp(t, f.h), "check_personal_link_offer", map[string]any{"event_type": "intro",
		"windows": []map[string]any{{"date": date(wed), "start": "07:00", "end": "19:00"}}, "only_inside_my_hours": true}), &limited)
	if len(limited.Windows) != 2 || limited.Windows[0].From != "09:00" || limited.Windows[0].To != "12:00" || limited.Windows[1].From != "13:00" || limited.Windows[1].To != "17:00" {
		t.Fatalf("want 9 to 12 and 1 to 5: %+v", limited.Windows)
	}
	if limited.NeedsOwner || !limited.CanCreate {
		t.Fatalf("a limited offer needs nothing: %+v", limited)
	}
}

// The same button on the Telegram panel: one tap trims the stretch to the owner's hours,
// the warning and the Allow button go, and Create link makes the link without an exception.
func TestOwnerAssistant_limitToAvailableHoursOnThePanel(t *testing.T) {
	f := newOwnerFixture(t)
	f.workWeek(t)
	wed, _ := aWeekday()
	panel := f.askFor(t, wed, "07:00", "19:00")
	if !strings.Contains(panel, "7:00 AM to 7:00 PM") {
		t.Fatalf("the panel as asked:\n%s", panel)
	}
	if _, ok := f.buttons()["Limit to available hours"]; !ok {
		t.Fatalf("no Limit to available hours button: %v", f.buttons())
	}
	f.tap(t, "Limit to available hours")
	panel = f.panel()
	if !strings.Contains(panel, "9:00 AM to 5:00 PM") || strings.Contains(panel, "7:00 AM") {
		t.Fatalf("the panel after limiting:\n%s", panel)
	}
	if _, ok := f.buttons()["Allow outside my hours"]; ok {
		t.Fatalf("Allow is still offered after limiting: %v", f.buttons())
	}
	if _, ok := f.buttons()["Limit to available hours"]; ok {
		t.Fatalf("Limit is still offered when nothing is outside: %v", f.buttons())
	}
	f.tap(t, "Create link")
	links := f.links(t)
	if len(links) != 1 {
		t.Fatalf("%d links after limiting and Create link; want 1", len(links))
	}
}
