package handler

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/calendar"
	"github.com/calnode/calnode/internal/personallink"
	"github.com/calnode/calnode/internal/slots"
)

// mcpAssistantParity maps every tool the Telegram assistant's model has to the MCP tool an
// outside agent uses for the same thing. The rule (CLAUDE.md): an assistant feature is not
// done until its MCP side exists. An entry that is not yet built says so, with the step it
// waits on, so the gap is written down rather than forgotten. Adding a Telegram tool without
// an entry here fails TestMCPAssistant_parityWithTelegram.
var mcpAssistantParity = map[string]string{
	// show_details is two things on Telegram: a link (windows), or with the guest's email
	// and book_at, a direct booking, which is book_for_guest here (checked below).
	"show_details": "create_personal_link",
	"list_links":   "list_personal_links",
	"resend_link":  "get_personal_link",
	"cancel_link":  "cancel_personal_link",
	"change_link":  "create_personal_link",
}

func connectMCPInternal(t *testing.T, h *Handler) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srvT, cliT := mcp.NewInMemoryTransports()
	go func() { _ = h.MCPServer().Run(ctx, srvT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, cliT, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestMCPAssistant_parityWithTelegram(t *testing.T) {
	f := newChatFixture(t)
	cs := connectMCPInternal(t, f.h)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		have[tool.Name] = tool
		// Apps decide when to ask the person before a call from these hints.
		if tool.Annotations == nil {
			t.Errorf("MCP tool %s has no annotations", tool.Name)
		}
	}
	for _, tg := range ownerTools() {
		name := tg.Function.Name
		target, ok := mcpAssistantParity[name]
		switch {
		case !ok:
			t.Errorf("Telegram tool %s has no MCP counterpart in mcpAssistantParity; build one or record why not", name)
		case strings.HasPrefix(target, "pending:"):
			t.Logf("Telegram tool %s: %s", name, target)
		case have[target] == nil:
			t.Errorf("Telegram tool %s maps to MCP tool %s, which the server does not have", name, target)
		}
	}
	// Parked with Live Chat in 1.28 (docs/parked/live-chat.md): gone, not hidden.
	for _, gone := range []string{"whats_waiting", "clear_waiting_item", "answer_guest"} {
		if have[gone] != nil {
			t.Errorf("parked tool %s is still on the server", gone)
		}
	}
	if have["book_for_guest"] == nil {
		t.Error("show_details' direct booking (book_at with an email) has no MCP counterpart, book_for_guest")
	}
	if init := cs.InitializeResult(); init == nil || !strings.Contains(strings.ToLower(init.Instructions), "personal link") {
		t.Error("the server gives agents no instructions about personal links")
	}
}

// callJSON calls a tool and returns its structured result as text, failing on a tool error.
func callJSON(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	blob, _ := json.Marshal(res.StructuredContent)
	if res.IsError {
		msg, _ := json.Marshal(res.Content)
		t.Fatalf("%s returned an error: %s", name, msg)
	}
	return string(blob)
}

// An agent sees the owner's links in the owner's words, gets the address only from the one
// link it asks for, sees what the guest left labelled as the guest's own text, and can cancel.
func TestMCPAssistant_listGetCancel(t *testing.T) {
	f := newChatFixture(t)
	ctx := context.Background()
	cs := connectMCPInternal(t, f.h)

	list := callJSON(t, cs, "list_personal_links", nil)
	if strings.Contains(list, f.token) {
		t.Fatal("list_personal_links carries a link's token")
	}
	var lo listPersonalLinksOut
	if err := json.Unmarshal([]byte(list), &lo); err != nil {
		t.Fatal(err)
	}
	if len(lo.Links) != 1 || lo.Total != 1 {
		t.Fatalf("listed %d of %d links; want 1", len(lo.Links), lo.Total)
	}
	got := lo.Links[0]
	if got.GuestName != "Bill Mathers" || got.Meeting != "Intro" || !got.Usable ||
		len(got.Windows) != 1 || got.Windows[0].Text == "" || lo.OwnerTimezone == "" {
		t.Errorf("listed link = %+v (zone %q)", got, lo.OwnerTimezone)
	}
	if empty := callJSON(t, cs, "list_personal_links", map[string]any{"guest_name": "nobody"}); !strings.Contains(empty, `"links":[]`) {
		t.Errorf("a name filter that matches nothing returned %s", empty)
	}

	one := callJSON(t, cs, "get_personal_link", map[string]any{"link_id": f.link.ID})
	var g getPersonalLinkOut
	if err := json.Unmarshal([]byte(one), &g); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(g.URL, "/i/"+f.token) || !strings.Contains(g.MessageToSend, g.URL) {
		t.Errorf("address = %q, message = %q", g.URL, g.MessageToSend)
	}
	if c := callJSON(t, cs, "cancel_personal_link", map[string]any{"link_id": f.link.ID}); !strings.Contains(c, `"status":"cancelled"`) {
		t.Errorf("cancel returned %s", c)
	}
	// Cancelled: no address any more, and a second cancel says why it did nothing.
	if again := callJSON(t, cs, "get_personal_link", map[string]any{"link_id": f.link.ID}); strings.Contains(again, f.token) {
		t.Error("a cancelled link still hands out its address")
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "cancel_personal_link", Arguments: map[string]any{"link_id": f.link.ID}})
	if err != nil || !res.IsError {
		t.Fatalf("cancelling twice: err %v, result %+v", err, res)
	}
	if blob, _ := json.Marshal(res.Content); !strings.Contains(string(blob), "already cancelled") {
		t.Errorf("second cancel said %s", blob)
	}
}

// Over HTTP each caller sees only their own links: another signed-in user cannot list,
// read or cancel the owner's.
func TestMCPAssistant_anotherUserSeesNothing(t *testing.T) {
	f := newChatFixture(t)
	if _, err := f.h.db.Exec(`INSERT INTO users (id, email, name, iana_timezone) VALUES ('u-other', 'other@example.com', 'Other', 'UTC')`); err != nil {
		t.Fatal(err)
	}
	ctx := withMCPCaller(context.Background(), mcpCaller{UserID: "u-other"})
	_, lo, err := f.h.mcpListPersonalLinks(ctx, nil, listPersonalLinksIn{})
	if err != nil || len(lo.Links) != 0 {
		t.Errorf("another user listed %d links (err %v)", len(lo.Links), err)
	}
	if _, _, err := f.h.mcpGetPersonalLink(ctx, nil, getPersonalLinkIn{LinkID: f.link.ID}); err == nil {
		t.Error("another user read the owner's link")
	}
	if _, _, err := f.h.mcpCancelPersonalLink(ctx, nil, cancelPersonalLinkIn{LinkID: f.link.ID}); err == nil {
		t.Error("another user cancelled the owner's link")
	}
	if l := f.reload(t); l.Status != personallink.StatusOpen {
		t.Errorf("link is %q; want open", l.Status)
	}
}

// toolError calls a tool that should refuse and returns its message.
func toolError(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !res.IsError {
		blob, _ := json.Marshal(res.StructuredContent)
		t.Fatalf("%s succeeded; want a refusal: %s", name, blob)
	}
	blob, _ := json.Marshal(res.Content)
	return string(blob)
}

func offerArgs(day int, start, end string) map[string]any {
	return map[string]any{
		"guest_name": "Ann Agent", "event_type": "intro", "topic": "the budget",
		"windows": []map[string]string{{"date": date(day), "start": start, "end": end}},
	}
}

// An agent checks an offer and makes the link: the days come back written out in the
// owner's zone, the link offers what the check said, and the guest's page opens.
func TestMCPAssistant_checkAndCreate(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectMCPInternal(t, f.h)

	var check mcpOfferCheck
	if err := json.Unmarshal([]byte(callJSON(t, cs, "check_personal_link_offer", offerArgs(3, "09:00", "11:00"))), &check); err != nil {
		t.Fatal(err)
	}
	if !check.CanCreate || check.TimesOffered != 4 || len(check.Windows) != 1 || check.Windows[0].Verdict != "open" ||
		!strings.Contains(check.Windows[0].Text, time.Now().UTC().AddDate(0, 0, 3).Format("Mon 2 Jan")) {
		t.Fatalf("check = %+v", check)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 0 {
		t.Fatalf("checking made %d links", n)
	}

	var made createPersonalLinkOut
	if err := json.Unmarshal([]byte(callJSON(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00"))), &made); err != nil {
		t.Fatal(err)
	}
	token := made.URL[strings.LastIndex(made.URL, "/i/")+3:]
	if made.LinkID == "" || token == "" || !strings.Contains(made.MessageToSend, made.URL) {
		t.Fatalf("created = %+v", made)
	}
	l, err := f.h.personalLinks().Get(context.Background(), f.userID, made.LinkID)
	if err != nil || l.GuestName != "Ann Agent" || l.Topic != "the budget" {
		t.Fatalf("stored link = %+v (%v)", l, err)
	}
	res, err := f.h.personalLinkSlots(context.Background(), l, "UTC")
	if err != nil || len(res.Slots) != check.TimesOffered {
		t.Fatalf("the link offers %d times; the check said %d (%v)", len(res.Slots), check.TimesOffered, err)
	}

	// Changing the offer keeps the link and its address.
	args := offerArgs(4, "13:00", "14:00")
	args["replaces_link_id"] = made.LinkID
	var changed createPersonalLinkOut
	if err := json.Unmarshal([]byte(callJSON(t, cs, "create_personal_link", args)), &changed); err != nil {
		t.Fatal(err)
	}
	if !changed.Replaced || changed.LinkID != made.LinkID || changed.URL != made.URL {
		t.Fatalf("changed = %+v; want the same link at the same address", changed)
	}
	if now, _ := f.h.personalLinks().Get(context.Background(), f.userID, made.LinkID); now.Status != personallink.StatusOpen || len(now.Windows) != 1 || now.Windows[0].End.Sub(now.Windows[0].Start) != time.Hour {
		t.Errorf("after the change the link is %q with windows %v; want open, with the one new hour", now.Status, now.Windows)
	}
}

// What an agent cannot do: offer a link with nothing in it, widen the owner's hours when the
// owner's setting keeps to them, or name a meeting type the owner does not have.
func TestMCPAssistant_createRefusals(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectMCPInternal(t, f.h)

	if msg := toolError(t, cs, "create_personal_link", map[string]any{
		"guest_name": "Ann", "event_type": "nope", "windows": []map[string]string{{"date": date(3), "start": "09:00", "end": "10:00"}},
	}); !strings.Contains(msg, "intro") {
		t.Errorf("an unknown meeting type did not list the real ones: %s", msg)
	}
	if msg := toolError(t, cs, "create_personal_link", offerArgs(3, "09:00", "09:15")); !strings.Contains(msg, "shorter than") {
		t.Errorf("a window shorter than the meeting: %s", msg)
	}

	// Busy the whole window.
	day, _ := time.Parse("2006-01-02", date(3))
	f.cal.mu.Lock()
	f.cal.busy = []slots.Interval{{Start: day.Add(8 * time.Hour), End: day.Add(12 * time.Hour)}}
	f.cal.mu.Unlock()
	if msg := toolError(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00")); !strings.Contains(msg, "busy the whole time") {
		t.Errorf("a fully busy offer: %s", msg)
	}
	f.cal.mu.Lock()
	f.cal.busy = nil
	f.cal.mu.Unlock()

	// The owner keeps links to their usual hours, and the day is closed: refused, and the
	// agent is told it is the owner's setting, not something it can change.
	if _, err := f.h.db.Exec(`UPDATE server_settings SET assistant_exceptions = 0 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	f.closeDay(t, 3)
	var check mcpOfferCheck
	if err := json.Unmarshal([]byte(callJSON(t, cs, "check_personal_link_offer", offerArgs(3, "09:00", "11:00"))), &check); err != nil {
		t.Fatal(err)
	}
	// With the setting off the owner cannot approve it either, so it is not offered as needing
	// approval: it is simply not offered.
	if check.CanCreate || check.Windows[0].Verdict != "outside_hours" || check.Windows[0].NeedsApproval || check.NeedsOwner {
		t.Fatalf("check outside hours = %+v", check)
	}
	if msg := toolError(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00")); !strings.Contains(msg, "Allow exceptions") {
		t.Errorf("outside hours with the setting off: %s", msg)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 0 {
		t.Fatalf("%d links made by refused calls", n)
	}
}

// The Telegram "Book it" for an agent: one exact time for a guest with an email, booked as
// the owner's invitation, with the manage link back. Outside the owner's hours it is refused,
// because only the owner's Allow tap can book there.
func TestMCPAssistant_bookForGuest(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectMCPInternal(t, f.h)
	args := map[string]any{"guest_name": "Ann Agent", "guest_email": "ann@example.com", "event_type": "intro", "date": date(3), "time": "09:00"}
	var out bookForGuestOut
	if err := json.Unmarshal([]byte(callJSON(t, cs, "book_for_guest", args)), &out); err != nil {
		t.Fatal(err)
	}
	if out.BookingID == "" || !strings.Contains(out.ManageURL, "/manage/") || !strings.HasPrefix(out.When.At, date(3)+"T09:00") {
		t.Fatalf("booked = %+v", out)
	}
	// The same time again: the owner has something then now.
	args["guest_email"] = "other@example.com"
	if msg := toolError(t, cs, "book_for_guest", args); !strings.Contains(msg, "already has something") {
		t.Errorf("a taken time: %s", msg)
	}
	f.closeDay(t, 4)
	args["date"] = date(4)
	if msg := toolError(t, cs, "book_for_guest", args); !strings.Contains(msg, "outside the times") {
		t.Errorf("a closed day: %s", msg)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM bookings`); n != 1 {
		t.Errorf("%d bookings; want 1", n)
	}
}

func fmtJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// A calendar event's title is for the owner's eyes on Telegram only. An agent hitting that
// very event, by every route it has, is told only that the owner is busy.
func TestMCPAssistant_calendarTitlesNeverReachAnAgent(t *testing.T) {
	f := newChatFixture(t)
	ctx := context.Background()
	links := f.h.personalLinks()
	_ = links.SaveGuestDetails(ctx, f.link.ID, "bill@example.com", "")
	clash := f.at(21, 0)
	f.cal.mu.Lock()
	f.cal.busy = []slots.Interval{{Start: clash.Add(-30 * time.Minute), End: clash.Add(30 * time.Minute)}}
	f.cal.titled = []calendar.BusyEvent{{Title: "Dentist", Start: clash.Add(-30 * time.Minute), End: clash.Add(30 * time.Minute)}}
	f.cal.mu.Unlock()
	cs := connectMCPInternal(t, f.h)

	var seen []string
	call := func(name string, args map[string]any) {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		blob, _ := json.Marshal(res)
		seen = append(seen, name+": "+string(blob))
	}
	day := clash.UTC().Format("2006-01-02")
	call("book_for_guest", map[string]any{"guest_name": "Ann", "guest_email": "ann@example.com", "event_type": "intro", "date": day, "time": "21:00"})
	call("check_personal_link_offer", map[string]any{"guest_name": "Ann", "event_type": "intro", "windows": []map[string]string{{"date": day, "start": "20:30", "end": "21:30"}}})
	call("get_personal_link", map[string]any{"link_id": f.link.ID})
	call("get_available_slots", map[string]any{"event_type_id": "intro", "date_from": day, "date_to": day})
	for _, s := range seen {
		if strings.Contains(s, "Dentist") {
			t.Errorf("a calendar title reached the agent: %s", s)
		}
	}
	if !strings.Contains(seen[0], "already has something") {
		t.Errorf("the agent was not told the owner is busy:\n%s", seen[0])
	}
}

// What the owner's agent does in their name reaches them on Telegram, and the Telegram
// assistant remembers it, so the two front ends never disagree about what exists.
func TestMCPAssistant_theOwnerIsToldOnTelegram(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectMCPInternal(t, f.h)
	var made createPersonalLinkOut
	if err := json.Unmarshal([]byte(callJSON(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00"))), &made); err != nil {
		t.Fatal(err)
	}
	if !f.anyText("From your AI app: a new link for Ann Agent") || !f.anyText(made.URL) {
		t.Errorf("the owner was not told about the link on Telegram: %v", f.texts())
	}
	if n := f.count(t, `SELECT COUNT(*) FROM assistant_messages WHERE role = 'event' AND content LIKE '%AI app%Ann Agent%'`); n != 1 {
		t.Errorf("the Telegram assistant's memory has %d records of it; want 1", n)
	}
	callJSON(t, cs, "cancel_personal_link", map[string]any{"link_id": made.LinkID})
	if !f.anyText("Ann Agent's link was cancelled") {
		t.Errorf("the owner was not told about the cancel: %v", f.texts())
	}
}

// Outside the owner's hours an agent cannot book, but it can hand the decision to the owner:
// the Telegram panel arrives with its Allow and Book it buttons, and only the taps book.
func TestMCPAssistant_askOwnerHandsADirectBookingToTheirTap(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	cs := connectMCPInternal(t, f.h)
	args := map[string]any{"guest_name": "Ann Agent", "guest_email": "ann@example.com", "event_type": "intro", "date": date(3), "time": "09:00"}
	if msg := toolError(t, cs, "book_for_guest", args); !strings.Contains(msg, "ask_owner") {
		t.Errorf("the refusal does not offer to ask the owner: %s", msg)
	}
	args["ask_owner"] = true
	if msg := toolError(t, cs, "book_for_guest", args); !strings.Contains(msg, "sent the details on Telegram") {
		t.Errorf("asking the owner: %s", msg)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM bookings`); n != 0 {
		t.Fatalf("%d bookings before the owner tapped", n)
	}
	f.tap(t, "Book anyway")
	if n := f.count(t, `SELECT COUNT(*) FROM bookings`); n != 1 {
		t.Fatalf("%d bookings after the owner's taps; want 1", n)
	}
}

// In person, as on Telegram: the place is looked up, the owner picks one of the results, and
// only a result can go on the link. An address the agent wrote itself is refused.
func TestMCPAssistant_inPersonPlaceComesFromTheSearch(t *testing.T) {
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`UPDATE event_types SET allow_in_person = 1 WHERE id = ?`, f.etID); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOOKMEET_GOOGLE_PLACES_KEY", "test-key")
	old := searchPlaces
	searchPlaces = func(context.Context, string, string) ([]string, error) {
		return []string{"Equator Coffee, 100 Example Street, Mill Valley", "Equator Coffee, 220 Sample Avenue, Sausalito"}, nil
	}
	t.Cleanup(func() { searchPlaces = old })
	cs := connectMCPInternal(t, f.h)

	args := offerArgs(3, "09:00", "11:00")
	args["place_query"] = "Equator Coffee"
	var check mcpOfferCheck
	if err := json.Unmarshal([]byte(callJSON(t, cs, "check_personal_link_offer", args)), &check); err != nil {
		t.Fatal(err)
	}
	if check.CanCreate || len(check.PlaceOptions) != 2 || !strings.Contains(check.Advice, "place_options") {
		t.Fatalf("check before picking a place = %+v", check)
	}
	args["place"] = "Equator Coffee, 1 Made Up Road"
	if msg := toolError(t, cs, "create_personal_link", args); !strings.Contains(msg, "place_options") {
		t.Errorf("a place the search did not return: %s", msg)
	}
	args["place"] = check.PlaceOptions[1]
	var made createPersonalLinkOut
	if err := json.Unmarshal([]byte(callJSON(t, cs, "create_personal_link", args)), &made); err != nil {
		t.Fatal(err)
	}
	l, err := f.h.personalLinks().Get(context.Background(), f.userID, made.LinkID)
	if err != nil || l.PlaceAddress != check.PlaceOptions[1] || l.PlaceName != "Equator Coffee" {
		t.Fatalf("stored place = %q / %q (%v)", l.PlaceName, l.PlaceAddress, err)
	}
}

// The check needs no guest: an agent may look at times before it knows who they are for.
func TestMCPAssistant_checkNeedsNoGuest(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectMCPInternal(t, f.h)
	res := callJSON(t, cs, "check_personal_link_offer", map[string]any{
		"event_type": "intro", "windows": []map[string]string{{"date": date(3), "start": "09:00", "end": "10:00"}},
	})
	if !strings.Contains(res, `"can_create":true`) {
		t.Errorf("check without a guest = %s", res)
	}
}

// With the setting on (the default), times outside the owner's usual hours are what Telegram
// asks the owner to confirm before a link exists. An agent gets the same: no link, and with
// ask_owner the owner's own panel, where Allow and Create link make it.
func TestMCPAssistant_timesOutsideUsualHoursNeedTheOwnersTap(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	cs := connectMCPInternal(t, f.h)
	var check mcpOfferCheck
	if err := json.Unmarshal([]byte(callJSON(t, cs, "check_personal_link_offer", offerArgs(3, "09:00", "11:00"))), &check); err != nil {
		t.Fatal(err)
	}
	if check.CanCreate || !check.NeedsOwner || !check.Windows[0].NeedsApproval || !strings.Contains(check.Advice, "ask_owner") {
		t.Fatalf("check = %+v", check)
	}
	if msg := toolError(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00")); !strings.Contains(msg, "ask_owner") {
		t.Errorf("create without the owner: %s", msg)
	}
	args := offerArgs(3, "09:00", "11:00")
	args["ask_owner"] = true
	if msg := toolError(t, cs, "create_personal_link", args); !strings.Contains(msg, "sent the details on Telegram") {
		t.Errorf("asking the owner: %s", msg)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 0 {
		t.Fatalf("%d links before the owner tapped", n)
	}
	f.tap(t, "Allow outside my availability")
	f.tap(t, "Create link")
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 1 {
		t.Fatalf("%d links after the owner's taps; want 1", n)
	}
}

// Days without times get the owner's usual hours, and days off are left out, as on Telegram.
func TestMCPAssistant_daysWithoutTimesUseUsualHours(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 4)
	cs := connectMCPInternal(t, f.h)
	var check mcpOfferCheck
	if err := json.Unmarshal([]byte(callJSON(t, cs, "check_personal_link_offer", map[string]any{
		"event_type": "intro", "windows": []map[string]string{{"date": date(3)}, {"date": date(4)}},
	})), &check); err != nil {
		t.Fatal(err)
	}
	if len(check.Windows) == 0 || len(check.SkippedDays) != 1 || check.NeedsOwner || !check.CanCreate {
		t.Fatalf("check = %+v", check)
	}
}
