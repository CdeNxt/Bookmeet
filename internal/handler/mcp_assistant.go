package handler

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/personallink"
)

// The personal booking assistant, for agents connected over MCP (Claude, ChatGPT and any
// other app that speaks it). The rule: what the owner can do with the assistant on Telegram,
// their own agent can do here, through the same cores. Telegram's taps are the owner's
// confirmation; an agent's call is not, so nothing here sets an owner waiver
// (OwnerApproved, OutsideRules, OverBookings, OwnerException), and nothing here returns
// calendar contents, conflict titles or taken times. mcpAssistantParity in the tests keeps
// the two front ends in step.
//
// Every reply carries times twice: as RFC 3339 instants for the agent to pass back, and as
// finished words in the owner's own zone and clock for the agent to show. The agent never
// converts a zone or works out a weekday.

// mcpGuide is the short capability guide (G1): what BookMeet does in the owner's words and
// the tool for each, from one source file. It goes first in the initialize result's
// instructions, because apps cut instructions at about 2,000 characters, and bookmeet_help
// returns it for apps that ignore instructions. TestMCPGuide_namesEveryToolAndNoOther keeps
// it in step with the tools.
//
//go:embed assets/mcp-guide.md
var mcpGuide string

// mcpInstructions is what a connected agent is told about this server as a whole: the guide,
// then the rules in detail. Apps that support it put it in the model's context; it is the
// agent's equivalent of the Telegram assistant's code-owned prompt.
var mcpInstructions = strings.TrimSpace(mcpGuide) + "\n\nIn detail:\n\n" + mcpRules

// mcpRules is how BookMeet's tools behave, in full. It follows the guide.
const mcpRules = `You do what the owner's BookMeet assistant on Telegram does.

Three ways to get a meeting booked:
1. The owner names one exact time and has the guest's email: book_for_guest. The guest gets the calendar invitation.
2. The owner wants to offer a choice of times: a personal link for one named guest, limited to the windows the owner chose. It opens BookMeet's booking page showing only those times and takes one booking; the guest moves or cancels it from the link in their confirmation email. Name a meeting type and the link is for that type; name none and the guest picks from all the owner's types, each where it fits. When the guest and times are clear, create_personal_link directly (it checks the offer itself); when a day is unclear, check_personal_link_offer and confirm with the owner first. Hand the owner the address and message_to_send; the owner sends it, never you.
3. Without the guest's email, a single time is a personal link whose one window is exactly the meeting's length.

A meeting type the owner keeps off their public booking page can still be named for a personal link or a booking; list_event_types shows only the ones on that page, and a refusal names every type the owner can use.

After a link is out: list_personal_links shows how each is going. get_personal_link gives one link's address again. To change an offer, create_personal_link with replaces_link_id. cancel_personal_link closes a link.

Dates and times you pass are calendar dates and clock times in the owner's own time zone, which every reply names; resolve "next Tuesday" against the today and now fields. Show times as the text fields say them. Pass times back exactly as the RFC 3339 fields give them. Never convert zones yourself.

You cannot, on your own, book over the owner's calendar, inside their minimum notice or outside their hours. Only the owner's own tap can:
- If your app shows BookMeet's cards, a tool that needs that tap returns an approval card right in this chat, saying what is in the way. Do not ask the owner to approve in words first: tell them in one line to tap the button on the card. This chat is the only place to approve it, so never offer Telegram or any other messaging app, and never set ask_owner. The tap can come after your reply and the card shows the result, so check (get_personal_link, list_bookings) before saying something was or was not done.
- The card also has the owner's own buttons for a personal link: change the meeting type, days, times or place, allow times outside their hours, create the link, discard it, and on a made link change it or cancel it. Chat and buttons both work. When the owner uses a button you are told what they tapped: go by that, and do not repeat or undo it. When the owner asks to see their calendar or availability while talking about BookMeet, meetings or booking, call show_calendar, not another calendar connector: it draws BookMeet's calendar card and knows their booking hours. When the owner wants a link kept to their usual hours ("only when I'm normally available"), pass only_inside_my_hours: BookMeet trims the times, you never do. When you are told the owner opened a link on the card, "this link" means that one until they go back to the list or open another.
- Otherwise, when a tool says only the owner can: tell the owner; if they want it anyway, call the tool again with ask_owner set to true, and the owner gets the decision to make with their own tap, on Telegram, or by email with a page in BookMeet to approve it on if they have no Telegram connected. Say which the tool says.
Say why a time is not available only as the tool words it: outside their hours, sooner than their minimum notice, and something on their calendar are different things.
The owner asking you for a meeting is their go-ahead to call the tool that makes it; ask first only before cancelling, or when you had to guess something.`

// mcpOwner is the person an assistant tool acts for, with what is needed to put a time in
// their words.
type mcpOwner struct {
	UserID string
	Name   string
	Loc    *time.Location
	H24    bool
}

// errNoOwner is returned when a tool that acts for one person has no one to act for.
var errNoOwner = errors.New("no BookMeet user is signed in on this connection")

// mcpAssistantOwner resolves who an assistant tool acts for: the signed-in caller over
// HTTP, or the workspace owner on the local stdio transport (run by the operator, who has
// full access already). Personal links belong to one person, so unlike the booking tools
// there is no "whole workspace" answer.
func (h *Handler) mcpAssistantOwner(ctx context.Context) (*mcpOwner, error) {
	userID := ""
	if c, ok := mcpCallerFromContext(ctx); ok {
		userID = c.UserID
	} else {
		_ = h.db.QueryRowContext(ctx, `SELECT id FROM users WHERE is_owner = 1 ORDER BY created_at LIMIT 1`).Scan(&userID)
	}
	if userID == "" {
		return nil, errNoOwner
	}
	return h.mcpOwnerByID(ctx, userID)
}

// mcpOwnerByID loads a user with what is needed to put a time in their words.
func (h *Handler) mcpOwnerByID(ctx context.Context, userID string) (*mcpOwner, error) {
	o := &mcpOwner{UserID: userID}
	var tz, timeFormat string
	if err := h.db.QueryRowContext(ctx,
		`SELECT name, iana_timezone, time_format FROM users WHERE id = ?`, userID).Scan(&o.Name, &tz, &timeFormat); err != nil {
		return nil, errNoOwner
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	o.Loc, o.H24 = loc, timeFormat == "24h"
	return o, nil
}

// clock is a time of day the way the owner reads one.
func (o *mcpOwner) clock(t time.Time) string {
	t = t.In(o.Loc)
	if o.H24 {
		return t.Format("15:04")
	}
	return t.Format("3:04 PM")
}

// when is an instant in the owner's words: "Tue 17 Nov, 9:30 AM".
func (o *mcpOwner) when(t time.Time) string {
	return t.In(o.Loc).Format("Mon 2 Jan") + ", " + o.clock(t)
}

// span is a stretch in the owner's words: "Tue 17 Nov, 9:00 AM to 12:00 PM", naming the
// second day only when it differs.
func (o *mcpOwner) span(start, end time.Time) string {
	s, e := start.In(o.Loc), end.In(o.Loc)
	if s.Format("2006-01-02") == e.Format("2006-01-02") {
		return o.when(s) + " to " + o.clock(e)
	}
	return o.when(s) + " to " + o.when(e)
}

func (o *mcpOwner) zone() string { return o.Loc.String() }

// zoneName is the owner's zone as people say it, for BookMeet's card: "Pacific time", not
// "America/Los_Angeles". Zones without an everyday name are called after their city
// ("Auckland time"); a zone with no city is left as it is ("UTC").
func (o *mcpOwner) zoneName() string { return zoneDisplayName(o.Loc.String()) }

// everydayZoneNames covers the zones people call by a region rather than a city.
var everydayZoneNames = map[string]string{
	"America/Los_Angeles": "Pacific time", "America/Vancouver": "Pacific time", "America/Tijuana": "Pacific time",
	"America/Denver": "Mountain time", "America/Edmonton": "Mountain time", "America/Boise": "Mountain time",
	"America/Phoenix": "Arizona time",
	"America/Chicago": "Central time", "America/Winnipeg": "Central time", "America/Mexico_City": "Mexico City time",
	"America/New_York": "Eastern time", "America/Toronto": "Eastern time", "America/Detroit": "Eastern time",
	"America/Halifax": "Atlantic time", "America/St_Johns": "Newfoundland time",
	"America/Anchorage": "Alaska time", "Pacific/Honolulu": "Hawaii time",
	"Europe/London": "UK time", "Europe/Dublin": "Irish time", "Europe/Lisbon": "Portugal time",
	"Europe/Paris": "Central European time", "Europe/Berlin": "Central European time", "Europe/Madrid": "Central European time",
	"Europe/Rome": "Central European time", "Europe/Amsterdam": "Central European time", "Europe/Brussels": "Central European time",
	"Europe/Vienna": "Central European time", "Europe/Zurich": "Central European time", "Europe/Stockholm": "Central European time",
	"Europe/Oslo": "Central European time", "Europe/Copenhagen": "Central European time", "Europe/Prague": "Central European time",
	"Europe/Warsaw": "Central European time", "Europe/Budapest": "Central European time",
	"Europe/Athens": "Eastern European time", "Europe/Helsinki": "Eastern European time", "Europe/Bucharest": "Eastern European time",
	"Europe/Kyiv": "Eastern European time", "Europe/Kiev": "Eastern European time",
	"Asia/Kolkata": "India time", "Asia/Calcutta": "India time", "Asia/Tokyo": "Japan time", "Asia/Shanghai": "China time",
	"Australia/Sydney": "Sydney time", "Australia/Melbourne": "Melbourne time",
	"UTC": "UTC", "Etc/UTC": "UTC", "Local": "UTC",
}

func zoneDisplayName(tz string) string {
	if n, ok := everydayZoneNames[tz]; ok {
		return n
	}
	i := strings.LastIndex(tz, "/")
	if i < 0 || strings.HasPrefix(tz, "Etc/") {
		return tz
	}
	return strings.ReplaceAll(tz[i+1:], "_", " ") + " time"
}

// timeSpan is a stretch of time as replies carry it: RFC 3339 and the owner's own words.
func (o *mcpOwner) timeSpan(start, end time.Time) mcpTimeSpan {
	t := mcpTimeSpan{Start: rfc3339OrEmpty(start), End: rfc3339OrEmpty(end), Text: o.span(start, end)}
	if !start.IsZero() && !end.IsZero() {
		a, z := start.In(o.Loc), end.In(o.Loc)
		t.Date, t.From, t.To = a.Format("2006-01-02"), a.Format("15:04"), z.Format("15:04")
		if z.Format("2006-01-02") != t.Date && t.To == "00:00" {
			t.To = "23:59" // a window to midnight: 24:00 is not a time a window accepts
		}
	}
	return t
}

// statusText is a link's status in plain words. It matches what the owner reads on
// Telegram (linkStatus), so the two front ends describe a link the same way.
func (o *mcpOwner) statusText(l *personallink.Link) string {
	switch l.Status {
	case personallink.StatusOpen:
		if l.LastOpenedAt.IsZero() {
			return "open, not opened yet"
		}
		return "open, last opened " + o.when(l.LastOpenedAt)
	case personallink.StatusProposed:
		return "open"
	case personallink.StatusFollowUp:
		return "open"
	case personallink.StatusBooked, personallink.StatusClaiming:
		return "booked"
	case personallink.StatusExpired:
		return "expired without a booking"
	case personallink.StatusCancelled:
		return "cancelled"
	default:
		return "replaced by a newer link"
	}
}

// ── shapes ───────────────────────────────────────────────────────────────────

type mcpTimeSpan struct {
	Start string `json:"start" jsonschema:"RFC 3339"`
	End   string `json:"end" jsonschema:"RFC 3339"`
	Text  string `json:"text" jsonschema:"the same stretch in the owner's time zone, ready to show"`
	// The same stretch as a window to pass back (check_personal_link_offer's windows), in the
	// owner's zone, so nobody converts zones: the card's editor starts from these.
	Date string `json:"date,omitempty" jsonschema:"the day it starts, YYYY-MM-DD, in the owner's time zone"`
	From string `json:"from,omitempty" jsonschema:"start, HH:MM 24-hour, in the owner's time zone"`
	To   string `json:"to,omitempty" jsonschema:"end, HH:MM 24-hour, in the owner's time zone"`
}

type mcpTimeAt struct {
	At   string `json:"at" jsonschema:"RFC 3339"`
	Text string `json:"text" jsonschema:"the same time in the owner's time zone, ready to show"`
}

type mcpLinkBrief struct {
	LinkID     string        `json:"link_id"`
	GuestName  string        `json:"guest_name"`
	Meeting    string        `json:"meeting" jsonschema:"the meeting type's name"`
	Topic      string        `json:"topic,omitempty"`
	Place      string        `json:"place,omitempty" jsonschema:"the confirmed address, for an in-person meeting"`
	Status     string        `json:"status" jsonschema:"open, proposed, followup, booked, expired, cancelled or replaced"`
	StatusText string        `json:"status_text" jsonschema:"the status in words, ready to show"`
	Usable     bool          `json:"usable" jsonschema:"the guest can still book from it; only a usable link has an address and can be cancelled"`
	Windows    []mcpTimeSpan `json:"windows" jsonschema:"the times the link offers"`
	OutsideOK  bool          `json:"outside_availability,omitempty" jsonschema:"the owner allowed this link to offer times outside their usual hours"`
	Booked     *mcpTimeAt    `json:"booked,omitempty" jsonschema:"when the meeting is, once booked"`
	BookingID  string        `json:"booking_id,omitempty" jsonschema:"pass to get_booking, reschedule_booking or cancel_booking"`
	Expires    mcpTimeAt     `json:"expires"`
}

// mcpLinkView builds the agent's view of a link: no token, no calendar.
func (h *Handler) mcpLinkView(ctx context.Context, o *mcpOwner, l *personallink.Link, names map[string]string) mcpLinkBrief {
	// A link whose booking was cancelled is open again: say so, as the admin's list does.
	l = h.linkAfterCancel(ctx, l)
	status := l.Status
	if status == personallink.StatusClaiming {
		status = personallink.StatusBooked // a booking in flight is "booked" a moment early
	}
	b := mcpLinkBrief{
		LinkID: l.ID, GuestName: l.GuestName, Meeting: linkMeetingName(l, names[l.EventTypeID]), Topic: l.Topic, Place: l.PlaceAddress,
		Status: status, StatusText: o.statusText(l), Usable: l.Active(), OutsideOK: l.OutsideAvailability,
		BookingID: l.BookingID, Windows: make([]mcpTimeSpan, 0, len(l.Windows)),
		Expires: mcpTimeAt{At: rfc3339OrEmpty(l.ExpiresAt), Text: o.when(l.ExpiresAt)},
	}
	if b.Meeting == "" {
		b.Meeting = "meeting"
	}
	for _, w := range l.Windows {
		b.Windows = append(b.Windows, o.timeSpan(w.Start, w.End))
	}
	if l.BookingID != "" {
		var start string
		if h.db.QueryRowContext(ctx, `SELECT start_at FROM bookings WHERE id = ?`, l.BookingID).Scan(&start) == nil {
			if t, err := time.Parse(time.RFC3339, start); err == nil {
				b.Booked = &mcpTimeAt{At: rfc3339OrEmpty(t), Text: o.when(t)}
			}
		}
	}
	return b
}

// eventTypeNames maps the owner's event type ids to names.
func (h *Handler) eventTypeNames(ctx context.Context, userID string) map[string]string {
	names := map[string]string{}
	rows, err := h.db.QueryContext(ctx, `SELECT id, name FROM event_types WHERE user_id = ?`, userID)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil {
			names[id] = name
		}
	}
	return names
}

// ── list_personal_links ──────────────────────────────────────────────────────

type listPersonalLinksIn struct {
	Status    string `json:"status,omitempty" jsonschema:"only links with this status: open, proposed, followup, booked, expired, cancelled or replaced. Use usable to see every link a guest can still book from"`
	GuestName string `json:"guest_name,omitempty" jsonschema:"only links for a guest whose name contains this"`
	Usable    bool   `json:"usable,omitempty" jsonschema:"only links a guest can still book from"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum links to return (default 20, maximum 100), newest first"`
}

type listPersonalLinksOut struct {
	OwnerTimezone string         `json:"owner_timezone" jsonschema:"the zone every text field is written in"`
	Now           mcpTimeAt      `json:"now"`
	Links         []mcpLinkBrief `json:"links"`
	Total         int            `json:"total" jsonschema:"how many links match, which may exceed the number returned"`
}

var personalLinkStatuses = map[string]bool{
	personallink.StatusOpen: true, personallink.StatusProposed: true, personallink.StatusFollowUp: true,
	personallink.StatusBooked: true, personallink.StatusExpired: true, personallink.StatusCancelled: true,
	personallink.StatusReplaced: true,
}

func (h *Handler) mcpListPersonalLinks(ctx context.Context, _ *mcp.CallToolRequest, in listPersonalLinksIn) (*mcp.CallToolResult, listPersonalLinksOut, error) {
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, listPersonalLinksOut{}, err
	}
	if in.Status != "" && !personalLinkStatuses[in.Status] {
		return nil, listPersonalLinksOut{}, fmt.Errorf("status must be one of open, proposed, followup, booked, expired, cancelled, replaced")
	}
	limit := 20
	if in.Limit > 0 {
		limit = min(in.Limit, 100)
	}
	links, err := h.personalLinks().List(ctx, o.UserID)
	if err != nil {
		return nil, listPersonalLinksOut{}, fmt.Errorf("list personal links: %w", err)
	}
	now := time.Now()
	out := listPersonalLinksOut{OwnerTimezone: o.zone(), Now: mcpTimeAt{At: rfc3339OrEmpty(now), Text: o.when(now)}, Links: []mcpLinkBrief{}}
	names := h.eventTypeNames(ctx, o.UserID)
	guest := strings.ToLower(strings.TrimSpace(in.GuestName))
	for _, l := range links {
		l = h.linkAfterCancel(ctx, l)
		status := l.Status
		if status == personallink.StatusClaiming {
			status = personallink.StatusBooked
		}
		if (in.Status != "" && status != in.Status) || (in.Usable && !l.Active()) ||
			(guest != "" && !strings.Contains(strings.ToLower(l.GuestName), guest)) {
			continue
		}
		out.Total++
		if len(out.Links) >= limit {
			continue
		}
		out.Links = append(out.Links, h.mcpLinkView(ctx, o, l, names))
	}
	return nil, out, nil
}

// ── get_personal_link ────────────────────────────────────────────────────────

type getPersonalLinkIn struct {
	LinkID string `json:"link_id" jsonschema:"from list_personal_links"`
}

type getPersonalLinkOut struct {
	mcpLinkBrief
	OwnerTimezone string `json:"owner_timezone"`
	URL           string `json:"url,omitempty" jsonschema:"the address to send the guest; present only while the link is usable"`
	MessageToSend string `json:"message_to_send,omitempty" jsonschema:"a message the owner can paste to the guest, with the address in it"`
	GuestEmail    string `json:"guest_email,omitempty"`
	GuestPhone    string `json:"guest_phone,omitempty"`
	EventType     string `json:"event_type,omitempty" jsonschema:"the meeting type's slug; absent when the guest picks from all the owner's types"`
}

func (h *Handler) mcpGetPersonalLink(ctx context.Context, _ *mcp.CallToolRequest, in getPersonalLinkIn) (*mcp.CallToolResult, getPersonalLinkOut, error) {
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, getPersonalLinkOut{}, err
	}
	links := h.personalLinks()
	l, err := links.Get(ctx, o.UserID, strings.TrimSpace(in.LinkID))
	if err != nil {
		return nil, getPersonalLinkOut{}, fmt.Errorf("no personal link with id %q. Call list_personal_links to find it", in.LinkID)
	}
	out := getPersonalLinkOut{
		mcpLinkBrief:  h.mcpLinkView(ctx, o, l, h.eventTypeNames(ctx, o.UserID)),
		OwnerTimezone: o.zone(), GuestEmail: l.GuestEmail, GuestPhone: l.GuestPhone,
	}
	if !l.AllTypes {
		_ = h.db.QueryRowContext(ctx, `SELECT slug FROM event_types WHERE id = ? AND user_id = ?`, l.EventTypeID, o.UserID).Scan(&out.EventType)
	}
	if l.Active() {
		token, err := links.Token(ctx, o.UserID, l.ID)
		if err != nil {
			return nil, getPersonalLinkOut{}, fmt.Errorf("read the link's address: %w", err)
		}
		out.URL = strings.TrimRight(h.publicURL(), "/") + "/i/" + token
		out.MessageToSend = "Here's a link to grab a time with me: " + out.URL
	}
	return nil, out, nil
}

// ── cancel_personal_link ─────────────────────────────────────────────────────

type cancelPersonalLinkIn struct {
	LinkID string `json:"link_id" jsonschema:"from list_personal_links"`
}

type cancelPersonalLinkOut struct {
	LinkID     string `json:"link_id"`
	GuestName  string `json:"guest_name"`
	Status     string `json:"status"`
	StatusText string `json:"status_text"`
}

func (h *Handler) mcpCancelPersonalLink(ctx context.Context, req *mcp.CallToolRequest, in cancelPersonalLinkIn) (*mcp.CallToolResult, cancelPersonalLinkOut, error) {
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, cancelPersonalLinkOut{}, err
	}
	links := h.personalLinks()
	id := strings.TrimSpace(in.LinkID)
	switch err := links.Cancel(ctx, o.UserID, id); {
	case errors.Is(err, personallink.ErrNotFound):
		return nil, cancelPersonalLinkOut{}, fmt.Errorf("no personal link with id %q. Call list_personal_links to find it", in.LinkID)
	case errors.Is(err, personallink.ErrNotBookable):
		l, _ := links.Get(ctx, o.UserID, id)
		if l != nil {
			return nil, cancelPersonalLinkOut{}, ownerRefusal(ctx, "This link is already "+o.statusText(l)+", so there is nothing to cancel.", fmt.Errorf("that link is already %s, so there is nothing to cancel", o.statusText(l)))
		}
		return nil, cancelPersonalLinkOut{}, ownerRefusal(ctx, "This link was already used or closed.", fmt.Errorf("that link was already used or closed"))
	case err != nil:
		return nil, cancelPersonalLinkOut{}, fmt.Errorf("cancel personal link: %w", err)
	}
	l, err := links.Get(ctx, o.UserID, id)
	if err != nil {
		return nil, cancelPersonalLinkOut{}, fmt.Errorf("read the cancelled link: %w", err)
	}
	h.agentDid(ctx, req, o, fmt.Sprintf("%s's link was cancelled. It no longer works.", l.GuestName),
		fmt.Sprintf("the owner cancelled %s's personal link.", l.GuestName))
	return nil, cancelPersonalLinkOut{LinkID: l.ID, GuestName: l.GuestName, Status: l.Status, StatusText: o.statusText(l)}, nil
}

// ── registration ─────────────────────────────────────────────────────────────

func boolPtr(b bool) *bool { return &b }

// readOnly and the others are the hints apps use to decide when to ask the person before
// a tool runs. Every tool carries one.
var (
	// Annotations (G2). Apps read them to decide when to ask the person first: Claude's
	// directory and ChatGPT's app review both require them on every tool. Only a read is
	// readOnlyHint; destructiveHint is true only on cancel tools; every hint that has a
	// value here is set, not left to the protocol's defaults (destructive, open world).
	toolReadOnly    = &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)}
	toolWrites      = &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(true)}
	toolDestructive = &mcp.ToolAnnotations{DestructiveHint: boolPtr(true), IdempotentHint: true, OpenWorldHint: boolPtr(true)}
)

// addAssistantTools registers the personal booking assistant's tools.
func (h *Handler) addAssistantTools(s *mcp.Server) {
	mcp.AddTool(s, withCard(&mcp.Tool{
		Name:        "list_personal_links",
		Title:       "See how my booking links are doing",
		Description: "See the owner's personal booking links, newest first: who each is for, the times it offers, and how it is going (not opened, opened, booked, expired, cancelled). No addresses; get_personal_link has one link's address.",
		Annotations: toolReadOnly,
	}), h.mcpListPersonalLinks)

	mcp.AddTool(s, withCard(&mcp.Tool{
		Name:        "get_personal_link",
		Title:       "Get one booking link again",
		Description: "Get one personal link in full: its address and a ready-to-paste message for the owner to send the guest again (only while the link can still be used), and the guest's email and phone if they gave them.",
		Annotations: toolReadOnly,
	}), h.mcpGetPersonalLink)

	// It draws the card ("Link cancelled"), and so it is one of the card's own tools: the
	// card's Cancel link button calls it, and the chat on Personal links lets the card
	// call only tools that carry the card (LinksChatTool).
	mcp.AddTool(s, withCard(&mcp.Tool{
		Name:        "cancel_personal_link",
		Title:       "Cancel a booking link",
		Description: "Cancel a personal link so the guest can no longer book from it. Ask the owner first, in one short question, and cancel only on their yes. The guest is not told. A link that was already booked, cancelled or replaced cannot be cancelled; to cancel the meeting itself, use cancel_booking with its booking_id.",
		Annotations: toolDestructive,
	}), h.mcpCancelPersonalLink)
}

// agentDid keeps the Telegram side in step with what the owner's agent did over MCP. In an
// app that shows cards the owner sees it where they asked, so nothing is sent anywhere else
// and only the memory is written. Otherwise the bot tells the owner (so nothing happens in their name unseen), and the Telegram assistant's
// memory records it (so "resend Bill's link" on Telegram knows about a link an agent made).
// Without a connected bot and linked chat it only remembers. Never put calendar contents
// here: the model reads this memory.
func (h *Handler) agentDid(ctx context.Context, req *mcp.CallToolRequest, o *mcpOwner, tell, memory string) {
	h.rememberFor(ctx, o.UserID, "event", "Through a connected AI app, "+memory)
	bot, _ := h.getTelegram()
	if bot == nil || mcpDrawsCards(req) {
		return
	}
	chatID, linked := h.telegramChatOf(ctx, o.UserID)
	if !linked {
		return
	}
	if _, err := bot.Send(ctx, chatID, "From your AI app: "+tell, nil); err != nil {
		h.logger.WarnContext(ctx, "mcp: tell owner", "error", err)
	}
}

// offerWords is a link's windows in the owner's words, for a message.
func offerWords(o *mcpOwner, l *personallink.Link) string {
	parts := make([]string, 0, len(l.Windows))
	for _, w := range l.Windows {
		parts = append(parts, o.span(w.Start, w.End))
	}
	return strings.Join(parts, "; ")
}
