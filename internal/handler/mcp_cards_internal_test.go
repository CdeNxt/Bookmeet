package handler

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/buildinfo"

	"github.com/calnode/calnode/internal/calendar"
	"github.com/calnode/calnode/internal/slots"
)

// connectCardApp connects as an app that draws MCP Apps cards, the way Claude does.
func connectCardApp(t *testing.T, h *Handler) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srvT, cliT := mcp.NewInMemoryTransports()
	go func() { _ = h.MCPServer().Run(ctx, srvT) }()
	caps := &mcp.ClientCapabilities{Extensions: map[string]any{
		mcpUIExtension: map[string]any{"mimeTypes": []string{mcpCardMIME}},
	}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "card-app", Version: "0"}, &mcp.ClientOptions{Capabilities: caps}).Connect(ctx, cliT, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// callRaw calls a tool and returns the whole result.
func callRaw(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

// approvalOf reads the ticket from a result's structured content and the key from _meta.
func approvalOf(t *testing.T, res *mcp.CallToolResult) (ticket, key string) {
	t.Helper()
	blob, _ := json.Marshal(res.StructuredContent)
	var out struct {
		Approval *mcpApprovalOut `json:"approval"`
	}
	_ = json.Unmarshal(blob, &out)
	if out.Approval == nil || out.Approval.Ticket == "" {
		t.Fatalf("no approval in %s", blob)
	}
	key, _ = res.Meta[approvalKeyMeta].(string)
	if key == "" {
		t.Fatalf("no approval key in _meta: %+v", res.Meta)
	}
	if strings.Contains(string(blob), key) {
		t.Fatal("the approval key is in the structured content, which the model can read")
	}
	return out.Approval.Ticket, key
}

func approve(t *testing.T, cs *mcp.ClientSession, ticket, key string) *mcp.CallToolResult {
	t.Helper()
	return callRaw(t, cs, "owner_approve", map[string]any{"ticket": ticket, "key": key})
}

// The card is served, every assistant tool points at it, and the approval tool is for the
// card alone: hidden from the model by visibility ["app"].
func TestMCPCards_theCardIsServedAndOwnerApproveIsAppOnly(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectCardApp(t, f.h)
	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: mcpCardURI()})
	if err != nil || len(res.Contents) != 1 || res.Contents[0].MIMEType != mcpCardMIME || !strings.Contains(res.Contents[0].Text, "ui/initialize") {
		t.Fatalf("card resource: %v %+v", err, res)
	}
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	withCards := map[string]bool{}
	for _, tool := range tools.Tools {
		ui, _ := tool.Meta["ui"].(map[string]any)
		if ui["resourceUri"] == mcpCardURI() {
			withCards[tool.Name] = true
		}
		if tool.Name == "owner_approve" {
			vis, _ := ui["visibility"].([]any)
			if len(vis) != 1 || vis[0] != "app" {
				t.Errorf("owner_approve visibility = %v; want [app]", ui["visibility"])
			}
		}
	}
	for _, name := range []string{"check_personal_link_offer", "create_personal_link", "book_for_guest", "list_personal_links", "get_personal_link", "owner_approve"} {
		if !withCards[name] {
			t.Errorf("%s has no card", name)
		}
	}
}

// Each version has its own card address, so an app cannot keep showing the last release's
// card, and an app still holding an older tool list is answered, not left blank.
func TestMCPCards_theAddressCarriesTheCardsHashAndOldOnesStillAnswer(t *testing.T) {
	// The address follows the card, not the version: a release that leaves the card alone
	// keeps it, and any change to the page or its description gives a new one.
	was := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = was })
	first := mcpCardURI()
	buildinfo.Version = "9.8.7"
	if got := mcpCardURI(); got != first {
		t.Errorf("a new version with the same card moved the address: %s, then %s", first, got)
	}
	if !strings.HasPrefix(first, "ui://bookmeet/card-") || !strings.HasSuffix(first, ".html") || len(first) != len("ui://bookmeet/card-")+12+len(".html") {
		t.Errorf("address = %s", first)
	}
	if mcpCardURIFor(mcpCardHTML+" ", mcpCardSays) == first || mcpCardURIFor(mcpCardHTML, mcpCardSays+" ") == first {
		t.Error("a changed card or description kept the old address")
	}
	f := newOwnerFixture(t)
	cs := connectCardApp(t, f.h)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if ui, ok := tool.Meta["ui"].(map[string]any); ok && ui["resourceUri"] != mcpCardURI() {
			t.Errorf("%s points at %v", tool.Name, ui["resourceUri"])
		}
	}
	listed, err := cs.ListResources(context.Background(), nil)
	if err != nil || len(listed.Resources) != 1 || listed.Resources[0].URI != mcpCardURI() {
		t.Fatalf("resources/list: %v %+v; want today's card alone", err, listed)
	}
	for _, uri := range []string{mcpCardURI(), "ui://bookmeet/card.html", "ui://bookmeet/card-1.55.3.html", "ui://bookmeet/card-1.55.4.html", "ui://bookmeet/card-dev.html"} {
		res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
		if err != nil || len(res.Contents) != 1 {
			t.Errorf("%s: %v", uri, err)
			continue
		}
		c := res.Contents[0]
		if c.URI != uri || c.MIMEType != mcpCardMIME || c.Text != mcpCardHTML || c.Meta["openai/widgetDescription"] != mcpCardSays {
			t.Errorf("%s answered %s %s, description %v", uri, c.URI, c.MIMEType, c.Meta["openai/widgetDescription"])
		}
	}
	if _, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "ui://bookmeet/other.html"}); err == nil {
		t.Error("an address that is not a card answered")
	}
}

// Times outside the owner's hours on an app that draws cards: no link, an Allow card, and
// one tap makes it. The ticket works once and only with its key.
func TestMCPCards_aTapApprovesALinkOutsideUsualHours(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	cs := connectCardApp(t, f.h)
	res := callRaw(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00"))
	if res.IsError {
		t.Fatalf("create on a card app: %+v", res.Content)
	}
	if text := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, "Only the owner's tap") {
		t.Errorf("the model was not told only the owner's tap approves: %s", text)
	}
	ticket, key := approvalOf(t, res)
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 0 {
		t.Fatalf("%d links before the tap", n)
	}
	if bad := approve(t, cs, ticket, "wrong-key"); !bad.IsError {
		t.Fatal("a wrong key approved")
	}
	// A fresh request gets a fresh ticket; the right key spends it.
	res = callRaw(t, cs, "create_personal_link", offerArgs(3, "09:00", "11:00"))
	ticket, key = approvalOf(t, res)
	if ok := approve(t, cs, ticket, key); ok.IsError {
		t.Fatalf("the owner's tap: %+v", ok.Content)
	}
	links := f.links(t)
	if len(links) != 1 || !links[0].OutsideAvailability {
		t.Fatalf("links = %+v; want one link that offers its whole windows", links)
	}
	if again := approve(t, cs, ticket, key); !again.IsError {
		t.Fatal("a ticket approved twice")
	}
}

// An app that does not draw cards gets no ticket, and cannot use owner_approve at all.
func TestMCPCards_aTextAppCannotApprove(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	cards := connectCardApp(t, f.h)
	res := callRaw(t, cards, "create_personal_link", offerArgs(3, "09:00", "11:00"))
	ticket, key := approvalOf(t, res)

	text := connectMCPInternal(t, f.h)
	if msg := toolError(t, text, "create_personal_link", offerArgs(3, "09:00", "11:00")); strings.Contains(msg, "ticket") {
		t.Errorf("a text app was handed an approval: %s", msg)
	}
	if msg := toolError(t, text, "owner_approve", map[string]any{"ticket": ticket, "key": key}); !strings.Contains(msg, "card") {
		t.Errorf("owner_approve from a text app: %s", msg)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 0 {
		t.Fatalf("%d links made without a card tap", n)
	}
}

// A direct booking outside hours, approved with a tap on the card.
func TestMCPCards_aTapApprovesADirectBookingOutsideHours(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	cs := connectCardApp(t, f.h)
	res := callRaw(t, cs, "book_for_guest", map[string]any{"guest_name": "Ann Agent", "guest_email": "ann@example.com", "event_type": "intro", "date": date(3), "time": "09:00"})
	ticket, key := approvalOf(t, res)
	if n := f.count(t, `SELECT COUNT(*) FROM bookings`); n != 0 {
		t.Fatalf("%d bookings before the tap", n)
	}
	if ok := approve(t, cs, ticket, key); ok.IsError {
		t.Fatalf("the owner's tap: %+v", ok.Content)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM bookings`); n != 1 {
		t.Fatalf("%d bookings after the tap; want 1", n)
	}
}

// Show my calendar: the card's own call draws the days asked about and names what is on the
// owner's calendar, each event its own block. The names are in the result's _meta and
// nowhere else: an AI app may show content and structuredContent to its model, even for a
// call the card made, and keeps _meta for the card. A text app cannot call the tool at all.
func TestMCPCards_showMyCalendarNamesEventsForTheCardOnly(t *testing.T) {
	f := newChatFixture(t)
	clash := f.at(21, 0)
	day := dayStart(clash, time.UTC)
	f.cal.mu.Lock()
	// Free/busy says two stretches; the calendar names the first, and an all-day event on
	// the day after.
	f.cal.busy = []slots.Interval{
		{Start: clash.Add(-30 * time.Minute), End: clash.Add(30 * time.Minute)},
		{Start: clash.Add(2 * time.Hour), End: clash.Add(3 * time.Hour)},
	}
	f.cal.titled = []calendar.BusyEvent{
		{Title: "Dentist", Start: clash.Add(-30 * time.Minute), End: clash.Add(30 * time.Minute)},
		{Title: "Conference", Start: day.AddDate(0, 0, 1), End: day.AddDate(0, 0, 2), AllDay: true},
		{Title: "Next month", Start: clash.AddDate(0, 1, 0), End: clash.AddDate(0, 1, 0).Add(time.Hour)},
	}
	f.cal.mu.Unlock()
	args := map[string]any{"dates": []string{day.AddDate(0, 0, 1).Format("2006-01-02")},
		"spans": []map[string]any{{"start": clash.UTC().Format(time.RFC3339), "end": clash.Add(time.Hour).UTC().Format(time.RFC3339)}}}

	cs := connectCardApp(t, f.h)
	res := callRaw(t, cs, "show_my_calendar", args)
	blob, _ := json.Marshal(res)
	if res.IsError || strings.Contains(string(blob), "Next month") {
		t.Fatalf("show_my_calendar: %s", blob)
	}
	// What a model could be shown: times only.
	forModel, _ := json.Marshal(map[string]any{"content": res.Content, "structuredContent": res.StructuredContent})
	if len(res.Content) == 0 || strings.Contains(string(forModel), "Dentist") || strings.Contains(string(forModel), "Conference") {
		t.Fatalf("a calendar title is in content or structuredContent: %s", forModel)
	}
	var out calendarDaysOut
	structured(t, res, &out)
	if !out.Checked || len(out.Days) != 2 {
		t.Fatalf("days: %s", blob)
	}
	d := out.Days[0]
	if len(d.Busy) != 2 || len(d.Asked) != 1 {
		t.Errorf("busy and asked, as times: %+v", d)
	}
	// What the card alone gets.
	var names calendarNames
	raw, _ := json.Marshal(res.Meta[calendarNamesMeta])
	if err := json.Unmarshal(raw, &names); err != nil || len(names.Days) != 2 {
		t.Fatalf("names in _meta: %v %s", err, raw)
	}
	n := names.Days[d.Date]
	if len(n.Events) != 1 || n.Events[0].Label != "Dentist" || n.Events[0].To-n.Events[0].From != 60 || len(n.AllDay) != 0 {
		t.Errorf("the named event: %+v", n)
	}
	// The stretch nothing names stays a plain busy stripe; the named one is not drawn twice.
	if len(n.Busy) != 1 || n.Busy[0].To-n.Busy[0].From != 60 || n.Busy[0].From == n.Events[0].From {
		t.Errorf("busy stripes beside the names: %+v", n.Busy)
	}
	if next := names.Days[out.Days[1].Date]; len(next.AllDay) != 1 || next.AllDay[0] != "Conference" {
		t.Errorf("the all-day event: %+v", next)
	}

	text := connectMCPInternal(t, f.h)
	if msg := toolError(t, text, "show_my_calendar", args); !strings.Contains(msg, "card") || strings.Contains(msg, "Dentist") {
		t.Errorf("show_my_calendar from a text app: %s", msg)
	}
}

// Every tool a model can call, in a card app and in a text app, with a named event on the
// calendar: no reply carries the event's title. The names are the card's alone.
func TestMCPCards_noModelToolCarriesACalendarTitle(t *testing.T) {
	f := newOwnerFixture(t)
	d2, _ := time.Parse("2006-01-02", date(2))
	f.cal.mu.Lock()
	f.cal.busy = []slots.Interval{{Start: d2.Add(10 * time.Hour), End: d2.Add(11 * time.Hour)}}
	f.cal.titled = []calendar.BusyEvent{{Title: "Xylophone lesson", Start: d2.Add(10 * time.Hour), End: d2.Add(11 * time.Hour)}}
	f.cal.mu.Unlock()
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"show_calendar", map[string]any{"date": date(2), "days": 2}},
		{"get_available_slots", map[string]any{"event_type_id": "intro", "date_from": date(2), "date_to": date(3)}},
		{"check_personal_link_offer", map[string]any{"guest_name": "Ann", "windows": []map[string]any{{"date": date(2), "start": "09:00", "end": "12:00"}}}},
		{"list_bookings", map[string]any{}},
	}
	for _, cs := range []*mcp.ClientSession{connectCardApp(t, f.h), connectMCPInternal(t, f.h)} {
		for _, c := range calls {
			res := callRaw(t, cs, c.tool, c.args)
			blob, _ := json.Marshal(res)
			if res.IsError {
				t.Errorf("%s: %s", c.tool, blob)
			}
			if strings.Contains(string(blob), "Xylophone") {
				t.Errorf("%s carries a calendar title: %s", c.tool, blob)
			}
		}
	}
}

// An approval card carries what Show my calendar needs: the meeting type and the times.
func TestMCPCards_approvalsCarryTheirTimesForTheCalendar(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	cs := connectCardApp(t, f.h)
	res := callRaw(t, cs, "book_for_guest", map[string]any{"guest_name": "Ann Agent", "guest_email": "ann@example.com", "event_type": "intro", "date": date(3), "time": "09:00"})
	sc, _ := json.Marshal(res.StructuredContent)
	var out struct {
		Approval *mcpApprovalOut `json:"approval"`
	}
	if err := json.Unmarshal(sc, &out); err != nil || out.Approval == nil || out.Approval.EventType != "intro" || len(out.Approval.Spans) != 1 {
		t.Fatalf("approval: %v %s", err, sc)
	}
}

// A time inside the minimum notice and over a calendar event: one card that says both, in
// those words and not "outside your hours"; the tap books it, and Telegram hears nothing.
func TestMCPCards_bookAnywaySaysEveryReasonAndTheTapBooks(t *testing.T) {
	realBookingClock(t)
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`UPDATE event_types SET min_notice_minutes = 4320, buffer_after_minutes = 30 WHERE slug = 'intro'`); err != nil {
		t.Fatal(err)
	}
	day, _ := time.Parse("2006-01-02", date(2))
	at := day.Add(10 * time.Hour)
	setBusy := func(start, end time.Time) {
		f.cal.mu.Lock()
		defer f.cal.mu.Unlock()
		f.cal.busy = []slots.Interval{{Start: start, End: end}}
		f.cal.titled = []calendar.BusyEvent{{Title: "Dentist", Start: start, End: end}}
	}
	cs := connectCardApp(t, f.h)
	args := map[string]any{"guest_name": "Ann Agent", "guest_email": "ann@example.com", "event_type": "intro", "date": date(2), "time": "10:00", "ask_owner": true}
	card := func(res *mcp.CallToolResult) string {
		blob, _ := json.Marshal(res.StructuredContent)
		if strings.Contains(string(blob), "Dentist") {
			t.Fatalf("a calendar title reached the app: %s", blob)
		}
		return string(blob)
	}
	before := len(f.texts())

	// Something that ends as the meeting would start: only the buffer is in the way.
	setBusy(at.Add(-time.Hour), at)
	got := card(callRaw(t, cs, "book_for_guest", args))
	for _, want := range []string{"3-day minimum notice", "inside the buffer", "Book anyway"} {
		if !strings.Contains(got, want) {
			t.Errorf("the card does not say %q: %s", want, got)
		}
	}
	if strings.Contains(got, "outside the hours") {
		t.Errorf("a time inside the owner's hours was called outside them: %s", got)
	}
	res := callRaw(t, cs, "book_for_guest", args)
	ticket, key := approvalOf(t, res)

	// Something new at the time itself since that card: not booked over unseen.
	setBusy(at, at.Add(30*time.Minute))
	again := approve(t, cs, ticket, key)
	if again.IsError || !strings.Contains(card(again), "You have something on your calendar") {
		t.Fatalf("a new clash: %+v", again.Content)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM bookings`); n != 0 {
		t.Fatalf("%d bookings before the owner saw the new clash", n)
	}
	ticket, key = approvalOf(t, again)
	if ok := approve(t, cs, ticket, key); ok.IsError {
		t.Fatalf("Book anyway: %+v", ok.Content)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM bookings`); n != 1 {
		t.Fatalf("%d bookings after Book anyway; want 1", n)
	}
	if sent := f.texts()[before:]; len(sent) != 0 {
		t.Errorf("a card app's booking was sent to Telegram: %v", sent)
	}
}

// With exceptions switched off, a card app is refused with the reason and is never sent to
// Telegram.
func TestMCPCards_aCardAppIsNeverSentToTelegram(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	if _, err := f.h.db.Exec(`UPDATE server_settings SET assistant_exceptions = 0 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	before := len(f.texts())
	cs := connectCardApp(t, f.h)
	msg := toolError(t, cs, "book_for_guest", map[string]any{"guest_name": "Ann Agent", "guest_email": "ann@example.com", "event_type": "intro", "date": date(3), "time": "09:00", "ask_owner": true})
	if !strings.Contains(msg, "outside the times") || strings.Contains(msg, "Telegram") {
		t.Errorf("refusal = %s", msg)
	}
	if sent := f.texts()[before:]; len(sent) != 0 {
		t.Errorf("sent to Telegram: %v", sent)
	}
}

// A link whose times are only short of the minimum notice is worded that way.
func TestMCPCards_shortNoticeIsNotCalledOutsideHours(t *testing.T) {
	realBookingClock(t)
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`UPDATE event_types SET min_notice_minutes = 4320 WHERE slug = 'intro'`); err != nil {
		t.Fatal(err)
	}
	cs := connectCardApp(t, f.h)
	res := callRaw(t, cs, "create_personal_link", offerArgs(2, "09:00", "11:00"))
	blob, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(blob), "short_notice") || !strings.Contains(string(blob), "Sooner than your minimum notice") {
		t.Errorf("offer = %s", blob)
	}
}

// realBookingClock undoes TestMain's pinned clock, which puts every test date far outside
// any minimum notice.
func realBookingClock(t *testing.T) {
	t.Helper()
	pinned := bookingNow
	bookingNow = time.Now
	t.Cleanup(func() { bookingNow = pinned })
}

// The card's buttons work from what the server hands it, so nobody converts a time zone:
// every stretch comes back as a window to pass straight back, a made link says which
// meeting type it is for, and the card's own tool lists the types to choose from.
func TestMCPCards_theCardGetsWhatItsButtonsNeed(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectCardApp(t, f.h)
	window := []map[string]any{{"date": date(2), "start": "10:00", "end": "12:00"}}

	var check mcpOfferCheck
	structured(t, callRaw(t, cs, "check_personal_link_offer", map[string]any{"event_type": "intro", "windows": window}), &check)
	if len(check.Windows) != 1 || check.Windows[0].Date != date(2) || check.Windows[0].From != "10:00" || check.Windows[0].To != "12:00" {
		t.Fatalf("the window does not come back as it went in: %+v", check.Windows)
	}

	// The card's Days and times editor sends the windows back as they came.
	back := []map[string]any{{"date": check.Windows[0].Date, "start": check.Windows[0].From, "end": check.Windows[0].To}}
	var made createPersonalLinkOut
	structured(t, callRaw(t, cs, "create_personal_link", map[string]any{"event_type": "intro", "guest_name": "Ann Agent", "windows": back}), &made)
	if made.LinkID == "" || made.EventType != "intro" {
		t.Fatalf("made link: %+v", made)
	}
	var one getPersonalLinkOut
	structured(t, callRaw(t, cs, "get_personal_link", map[string]any{"link_id": made.LinkID}), &one)
	if one.EventType != "intro" || len(one.Windows) != 1 || one.Windows[0].Date != date(2) || one.Windows[0].From != "10:00" || one.Windows[0].To != "12:00" {
		t.Fatalf("one link: %+v", one)
	}

	// Change on the card: the same address, new times, no second link.
	changed := []map[string]any{{"date": date(2), "start": "13:00", "end": "15:00"}}
	var again createPersonalLinkOut
	structured(t, callRaw(t, cs, "create_personal_link", map[string]any{"event_type": one.EventType, "guest_name": one.GuestName, "windows": changed, "replaces_link_id": made.LinkID}), &again)
	if !again.Replaced || again.URL != made.URL {
		t.Fatalf("change: %+v", again)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM personal_links`); n != 1 {
		t.Fatalf("%d links after a change; want 1", n)
	}

	var types cardMeetingTypesOut
	structured(t, callRaw(t, cs, "card_meeting_types", map[string]any{}), &types)
	found := false
	for _, ty := range types.Types {
		found = found || (ty.Slug == "intro" && ty.Minutes > 0 && ty.Name != "")
	}
	if !found {
		t.Fatalf("meeting types: %+v", types)
	}
}

// Another user's meeting types never reach the card.
func TestMCPCards_meetingTypesAreTheOwnersOwn(t *testing.T) {
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`INSERT INTO users (id, email, name) VALUES ('other-user', 'other@example.com', 'Other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.db.Exec(`INSERT INTO event_types (id, user_id, slug, name, duration_minutes) VALUES ('et-other', 'other-user', 'not-yours', 'Not yours', 30)`); err != nil {
		t.Fatal(err)
	}
	var types cardMeetingTypesOut
	structured(t, callRaw(t, connectCardApp(t, f.h), "card_meeting_types", map[string]any{}), &types)
	for _, ty := range types.Types {
		if ty.Slug == "not-yours" {
			t.Fatalf("another user's meeting type reached the card: %+v", types)
		}
	}
	if len(types.Types) == 0 {
		t.Fatal("the owner's own types are missing")
	}
}

func structured(t *testing.T, res *mcp.CallToolResult, into any) {
	t.Helper()
	blob, _ := json.Marshal(res.StructuredContent)
	if res.IsError {
		c, _ := json.Marshal(res.Content)
		t.Fatalf("tool error: %s", c)
	}
	if err := json.Unmarshal(blob, into); err != nil {
		t.Fatalf("structured content: %v %s", err, blob)
	}
}

// "Show my calendar" asked in the chat: the assistant's own tool says each day in words and
// in times only. A calendar event's title and a booking's guest never reach the model; the
// card fetches its picture itself, by whole days.
func TestMCPCards_showCalendarGivesTheModelTimesOnly(t *testing.T) {
	f := newChatFixture(t)
	clash := f.at(21, 0)
	f.cal.mu.Lock()
	f.cal.busy = []slots.Interval{{Start: clash.Add(-30 * time.Minute), End: clash.Add(30 * time.Minute)}}
	f.cal.titled = []calendar.BusyEvent{{Title: "Dentist", Start: clash.Add(-30 * time.Minute), End: clash.Add(30 * time.Minute)}}
	f.cal.mu.Unlock()
	day := clash.UTC().Format("2006-01-02")

	// A text app gets the same answer in words: this tool is not card-only.
	text := connectMCPInternal(t, f.h)
	res := callRaw(t, text, "show_calendar", map[string]any{"date": day, "days": 2})
	blob, _ := json.Marshal(res)
	if res.IsError || strings.Contains(string(blob), "Dentist") {
		t.Fatalf("show_calendar: %s", blob)
	}
	var out showCalendarOut
	structured(t, res, &out)
	if len(out.Days) != 2 || out.Days[0].Date != day || len(out.Dates) != 2 {
		t.Fatalf("days: %+v", out)
	}
	d := out.Days[0]
	if !out.Checked || len(d.Busy) == 0 || len(d.Open) == 0 || len(d.Hours) == 0 || !strings.Contains(d.Summary, "busy ") || !strings.Contains(d.Summary, " can be booked ") {
		t.Fatalf("the day is not said in full: %+v", d)
	}
	for _, o := range d.Open {
		for _, b := range d.Busy {
			if o == b {
				t.Fatalf("a busy stretch is offered as open: %+v", d)
			}
		}
	}

	// The card draws the same days from its own tool, with no stretch "asked for".
	cs := connectCardApp(t, f.h)
	var drawn calendarDaysOut
	structured(t, callRaw(t, cs, "show_my_calendar", map[string]any{"event_type": out.EventType, "dates": out.Dates}), &drawn)
	if len(drawn.Days) != 2 || len(drawn.Days[0].Busy) == 0 || len(drawn.Days[0].Asked) != 0 {
		t.Fatalf("the card's days: %+v", drawn)
	}

	if msg := toolError(t, text, "show_calendar", map[string]any{"date": day, "days": 30}); !strings.Contains(msg, "7 days") {
		t.Errorf("more than a week: %s", msg)
	}
	if msg := toolError(t, text, "show_calendar", map[string]any{"date": "yesterday"}); !strings.Contains(msg, "YYYY-MM-DD") {
		t.Errorf("a bad date: %s", msg)
	}
}

// A booking shows the model a busy time, never who it is with.
func TestMCPCards_showCalendarNamesNoGuest(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectCardApp(t, f.h)
	booked := callRaw(t, cs, "book_for_guest", map[string]any{"guest_name": "Zelda Secretguest", "guest_email": "zelda@example.com", "event_type": "intro", "date": date(2), "time": "10:00"})
	if booked.IsError {
		c, _ := json.Marshal(booked.Content)
		t.Fatalf("book: %s", c)
	}
	res := callRaw(t, cs, "show_calendar", map[string]any{"date": date(2)})
	blob, _ := json.Marshal(res)
	if res.IsError || strings.Contains(string(blob), "Zelda") || strings.Contains(string(blob), "Secretguest") {
		t.Fatalf("show_calendar names the guest: %s", blob)
	}
	var out showCalendarOut
	structured(t, res, &out)
	if len(out.Days) != 1 || len(out.Days[0].Busy) == 0 || !strings.Contains(out.Days[0].Busy[0], "10:00") {
		t.Fatalf("the booking is not a busy time: %+v", out.Days)
	}
}

// The line the assistant writes under the offer card names the owner's next tap, and stays
// true after the owner taps (1.55.4). Jason's card showed the place already picked under
// "Pick the Equator Coffee location on the card"; the line has to cover the pick and the tap
// after it, and a card with nothing left to pick says to check it and tap Create link.
func TestMCPCards_theLineUnderTheCardNamesTheNextTap(t *testing.T) {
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
	cs := connectCardApp(t, f.h)
	window := []map[string]any{{"date": date(2), "start": "10:00", "end": "12:00"}}
	args := map[string]any{"event_type": "intro", "guest_name": "Alex", "windows": window, "place_query": "Equator Coffee"}

	res := callRaw(t, cs, "create_personal_link", args)
	said := ""
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			said += tc.Text
		}
	}
	if !strings.Contains(said, `"Pick a place on the card, then tap Create link."`) {
		t.Errorf("place still to pick, the assistant is told: %q", said)
	}

	var check mcpOfferCheck
	structured(t, callRaw(t, cs, "check_personal_link_offer", args), &check)
	if !strings.Contains(check.Advice, "then tap Create link") {
		t.Errorf("check with a place to pick, advice: %q", check.Advice)
	}
	args["place"] = check.PlaceOptions[0]
	structured(t, callRaw(t, cs, "check_personal_link_offer", args), &check)
	if !check.CanCreate || !strings.Contains(check.Advice, `"Check the card and tap Create link."`) || strings.Contains(check.Advice, "place_options") {
		t.Errorf("check with the place picked, advice: %q", check.Advice)
	}
	args["replaces_link_id"] = "pl-anything"
	structured(t, callRaw(t, cs, "check_personal_link_offer", args), &check)
	if !strings.Contains(check.Advice, "tap Save changes") {
		t.Errorf("a change, advice: %q", check.Advice)
	}
}

// The card names the owner's zone the way people say it (1.55.4), not by its code.
func TestMCPCards_theZoneIsNamedAsPeopleSayIt(t *testing.T) {
	for tz, want := range map[string]string{
		"America/Los_Angeles":            "Pacific time",
		"America/New_York":               "Eastern time",
		"Europe/London":                  "UK time",
		"Pacific/Auckland":               "Auckland time",
		"America/Argentina/Buenos_Aires": "Buenos Aires time",
		"UTC":                            "UTC",
		"Etc/GMT+5":                      "Etc/GMT+5",
	} {
		if got := zoneDisplayName(tz); got != want {
			t.Errorf("zoneDisplayName(%q) = %q; want %q", tz, got, want)
		}
	}
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`UPDATE users SET iana_timezone = 'America/Los_Angeles'`); err != nil {
		t.Fatal(err)
	}
	cs := connectCardApp(t, f.h)
	var check mcpOfferCheck
	structured(t, callRaw(t, cs, "check_personal_link_offer", map[string]any{"event_type": "intro", "windows": []map[string]any{{"date": date(2)}}}), &check)
	if check.OwnerTimezone != "America/Los_Angeles" || check.OwnerZoneName != "Pacific time" {
		t.Errorf("offer zone = %q, named %q", check.OwnerTimezone, check.OwnerZoneName)
	}
}
