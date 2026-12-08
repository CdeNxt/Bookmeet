package handler

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/calendar"
	"github.com/calnode/calnode/internal/personallink"
	"github.com/calnode/calnode/internal/slots"
)

// The card's "Show my calendar": the days a link or booking is about, drawn on the card so
// the owner can see what is around the times before tapping. The tool is app-only (the model
// cannot call it) and refuses an app that draws no cards.
//
// What is on the owner's calendar is named on the card, each event its own block. The names
// travel in the result's _meta only (calendarNamesMeta), never in content or
// structuredContent: an AI app may show those two to its model even for a call the card
// made (ChatGPT does), and keeps _meta for the card alone. So the result proper says busy
// and free times only, exactly as before, and a host that drops _meta draws plain "Busy"
// stripes. Nothing else in the MCP server carries a calendar title. Titles are read for the
// card and not stored.

// calendarNamesMeta is the _meta key the event names travel under. For the card only.
const calendarNamesMeta = "bookmeet/calendarNames"

// calendarNames is what the card draws in place of plain busy stripes, day by day.
type calendarNames struct {
	Days map[string]calendarNamedDay `json:"days"`
}

type calendarNamedDay struct {
	Events []calendarBlock `json:"events"`  // each event, with its title
	AllDay []string        `json:"all_day"` // all-day events that block time
	Busy   []calendarBlock `json:"busy"`    // busy time nothing names
}

const calendarMaxDays = 7

type calendarSpanIn struct {
	Start string `json:"start" jsonschema:"RFC 3339"`
	End   string `json:"end" jsonschema:"RFC 3339"`
}

type calendarDaysIn struct {
	EventType string           `json:"event_type,omitempty" jsonschema:"slug of the meeting type, for the owner's usual hours"`
	Spans     []calendarSpanIn `json:"spans,omitempty" jsonschema:"the times the card is about"`
	Dates     []string         `json:"dates,omitempty" jsonschema:"whole days to show, YYYY-MM-DD in the owner's time zone, when no particular times are asked about"`
}

// calendarBlock is a stretch of one day, in minutes after the owner's midnight.
type calendarBlock struct {
	From  int    `json:"from"`
	To    int    `json:"to"`
	Label string `json:"label,omitempty"`
}

type calendarDay struct {
	Date     string          `json:"date"`
	Text     string          `json:"text"`
	Hours    []calendarBlock `json:"hours"`
	Busy     []calendarBlock `json:"busy"`
	Bookings []calendarBlock `json:"bookings"`
	Asked    []calendarBlock `json:"asked"`
}

type calendarDaysOut struct {
	Zone     string        `json:"zone"`
	ZoneName string        `json:"zone_name,omitempty"`
	H24      bool          `json:"h24"`
	Checked  bool          `json:"calendar_checked"`
	Days     []calendarDay `json:"days"`
}

func (h *Handler) mcpCalendarDays(ctx context.Context, req *mcp.CallToolRequest, in calendarDaysIn) (*mcp.CallToolResult, calendarDaysOut, error) {
	if !mcpDrawsCards(req) {
		return nil, calendarDaysOut{}, errors.New("the calendar view is part of BookMeet's card; this app does not show cards")
	}
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, calendarDaysOut{}, err
	}
	// The days the spans touch, in the owner's zone.
	var spans []slots.Interval
	days := map[string]bool{}
	for _, s := range in.Spans {
		a, errA := time.Parse(time.RFC3339, s.Start)
		z, errZ := time.Parse(time.RFC3339, s.End)
		if errA != nil || errZ != nil || !z.After(a) {
			continue
		}
		spans = append(spans, slots.Interval{Start: a, End: z})
		for d := dayStart(a, o.Loc); d.Before(z) && len(days) <= calendarMaxDays; d = d.AddDate(0, 0, 1) {
			days[d.Format("2006-01-02")] = true
		}
	}
	for _, d := range in.Dates {
		if _, err := time.ParseInLocation("2006-01-02", d, o.Loc); err == nil && len(days) <= calendarMaxDays {
			days[d] = true
		}
	}
	if len(days) == 0 {
		return nil, calendarDaysOut{}, errors.New("no days to show")
	}
	dates := make([]string, 0, len(days))
	for d := range days {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	if len(dates) > calendarMaxDays {
		dates = dates[:calendarMaxDays]
	}
	first, _ := time.ParseInLocation("2006-01-02", dates[0], o.Loc)
	last, _ := time.ParseInLocation("2006-01-02", dates[len(dates)-1], o.Loc)
	from, to := first, last.AddDate(0, 0, 1)

	out := calendarDaysOut{Zone: o.zone(), ZoneName: o.zoneName(), H24: o.H24}

	// Busy times from the owner's calendars, minus the events BookMeet put there itself:
	// those are drawn as bookings, from BookMeet's own records.
	// For the card alone (_meta): the same time named, event by event, where the calendar
	// can say (Google), and what is left over, which stays a plain "Busy" stripe.
	var busy, unnamed []slots.Interval
	var events, allDay []calendar.BusyEvent
	if gc := h.getCal(); gc != nil {
		b, err := gc.FreeBusy(ctx, o.UserID, from, to)
		if err == nil {
			out.Checked = true
			own, _ := h.ownCalendarEvents(ctx, o.UserID, from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano))
			busy = slots.SubtractIntervals(b, own)
			var named []slots.Interval
			for _, e := range gc.BusyEvents(ctx, o.UserID, from, to) {
				if e.AllDay {
					// Dates, not times: the same days in the owner's zone.
					s, z := e.Start.UTC(), e.End.UTC()
					e.Start = time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, o.Loc)
					e.End = time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, o.Loc)
				}
				if !e.End.After(e.Start) || !e.Start.Before(to) || !e.End.After(from) || isOwnEvent(e, own) {
					continue
				}
				// An all-day event that blocks time keeps its stripe down the whole day,
				// under its name at the top: the day really is taken.
				if e.AllDay {
					allDay = append(allDay, e)
					continue
				}
				named = append(named, slots.Interval{Start: e.Start, End: e.End})
				events = append(events, e)
			}
			unnamed = slots.SubtractIntervals(busy, named)
		}
	}
	bookings, err := h.ownerBookingsBetween(ctx, o.UserID, from, to)
	if err != nil {
		return nil, calendarDaysOut{}, err
	}

	var etID string
	if slug := strings.TrimSpace(in.EventType); slug != "" {
		if et, _, err := h.offerType(ctx, o.UserID, slug); err == nil && et != nil {
			etID = et.ID
		}
	}
	usual := &ownerSession{h: h, userID: o.UserID, prof: ownerProfile{Name: o.Name, Loc: o.Loc, H24: o.H24}}

	names := calendarNames{Days: map[string]calendarNamedDay{}}
	for _, date := range dates {
		d0, _ := time.ParseInLocation("2006-01-02", date, o.Loc)
		day := calendarDay{Date: date, Text: d0.Format("Mon 2 Jan"),
			Hours: []calendarBlock{}, Busy: []calendarBlock{}, Bookings: []calendarBlock{}, Asked: []calendarBlock{}}
		if etID != "" {
			if hrs, err := usual.usualHours(ctx, etID, date); err == nil {
				for _, s := range hrs {
					day.Hours = append(day.Hours, calendarBlock{From: s[0], To: s[1]})
				}
			}
		}
		day.Busy = clipToDay(busy, d0, o.Loc)
		n := calendarNamedDay{Events: []calendarBlock{}, AllDay: []string{}, Busy: clipToDay(unnamed, d0, o.Loc)}
		for _, e := range events {
			for _, blk := range clipToDay([]slots.Interval{{Start: e.Start, End: e.End}}, d0, o.Loc) {
				blk.Label = e.Title
				n.Events = append(n.Events, blk)
			}
		}
		for _, e := range allDay {
			if len(clipToDay([]slots.Interval{{Start: e.Start, End: e.End}}, d0, o.Loc)) > 0 {
				n.AllDay = append(n.AllDay, e.Title)
			}
		}
		if len(n.Events)+len(n.AllDay) > 0 {
			names.Days[date] = n
		}
		for _, b := range bookings {
			for _, blk := range clipToDay([]slots.Interval{b.iv}, d0, o.Loc) {
				blk.Label = b.label
				day.Bookings = append(day.Bookings, blk)
			}
		}
		day.Asked = clipToDay(spans, d0, o.Loc)
		out.Days = append(out.Days, day)
	}
	if len(names.Days) == 0 {
		return nil, out, nil
	}
	return &mcp.CallToolResult{Meta: mcp.Meta{calendarNamesMeta: names}}, out, nil
}

// isOwnEvent: the calendar event is one BookMeet made for a booking, which the card draws
// from BookMeet's own records instead.
func isOwnEvent(e calendar.BusyEvent, own []slots.Interval) bool {
	for _, o := range own {
		if e.Start.Equal(o.Start) && e.End.Equal(o.End) {
			return true
		}
	}
	return false
}

func dayStart(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}

// clipToDay is the part of each interval that falls on one of the owner's days, in minutes.
func clipToDay(ivs []slots.Interval, d0 time.Time, loc *time.Location) []calendarBlock {
	d1 := time.Date(d0.Year(), d0.Month(), d0.Day()+1, 0, 0, 0, 0, loc)
	out := []calendarBlock{}
	for _, iv := range ivs {
		a, z := iv.Start, iv.End
		if !a.Before(d1) || !z.After(d0) {
			continue
		}
		if a.Before(d0) {
			a = d0
		}
		if z.After(d1) {
			z = d1
		}
		out = append(out, calendarBlock{From: int(a.Sub(d0).Minutes()), To: int(z.Sub(d0).Minutes())})
	}
	return out
}

type ownerBooking struct {
	iv    slots.Interval
	label string
}

// ownerBookingsBetween is the owner's confirmed BookMeet bookings in a range, labelled by
// meeting type and guest: the owner's own records, the same the agent can list.
func (h *Handler) ownerBookingsBetween(ctx context.Context, userID string, from, to time.Time) ([]ownerBooking, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT b.start_at, b.end_at, COALESCE(et.name, ''),
		       COALESCE((SELECT a.name FROM booking_attendees a WHERE a.booking_id = b.id ORDER BY a.is_organizer DESC LIMIT 1), '')
		FROM bookings b
		JOIN booking_hosts bh ON bh.booking_id = b.id
		LEFT JOIN event_types et ON et.id = b.event_type_id
		WHERE bh.user_id = ? AND b.status = 'confirmed' AND b.start_at < ? AND b.end_at > ?`,
		userID, to.UTC().Format(time.RFC3339Nano), from.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ownerBooking
	for rows.Next() {
		var s, e, et, guest string
		if err := rows.Scan(&s, &e, &et, &guest); err != nil {
			return nil, err
		}
		a, errA := time.Parse(time.RFC3339Nano, s)
		z, errZ := time.Parse(time.RFC3339Nano, e)
		if errA != nil || errZ != nil {
			continue
		}
		label := et
		if guest != "" {
			label = strings.TrimSpace(et + " · " + guest)
		}
		out = append(out, ownerBooking{iv: slots.Interval{Start: a, End: z}, label: label})
	}
	return out, rows.Err()
}

// ── show_calendar: the calendar the assistant can ask for ─────────────────────────────
//
// "Show my calendar" asked in the chat. The assistant calls this; in an app that draws
// cards the card then fetches the picture itself (show_my_calendar, card only), and
// everywhere else the reply is in words. What the model gets is computed busy and free
// time only: no event titles, no guests, no meeting names.

type showCalendarIn struct {
	Date      string `json:"date,omitempty" jsonschema:"the first day to show, YYYY-MM-DD in the owner's time zone. Omit for today"`
	Days      int    `json:"days,omitempty" jsonschema:"how many days from that day, 1 to 7. Omit for one day; a week is 7"`
	EventType string `json:"event_type,omitempty" jsonschema:"slug of one of the owner's meeting types (list_event_types), to see when that meeting could be booked. Omit for the owner's shortest meeting"`
}

type showCalendarDay struct {
	Date    string   `json:"date"`
	Text    string   `json:"text" jsonschema:"the day, written out"`
	Hours   []string `json:"booking_hours" jsonschema:"the hours the owner takes meetings that day; empty on a day off"`
	Busy    []string `json:"busy" jsonschema:"when the owner is busy, from their calendars and their BookMeet bookings; times only"`
	Open    []string `json:"open" jsonschema:"when the meeting could be booked, after the owner's hours, minimum notice, buffers and busy times"`
	Summary string   `json:"summary" jsonschema:"for you, the assistant, not shown to the owner: the day in one sentence, ready to say"`
	// OwnerSummary is the same sentence to the owner, for BookMeet's card.
	OwnerSummary string `json:"owner_summary" jsonschema:"the same in the owner's words, for BookMeet's card"`
}

type showCalendarOut struct {
	OwnerTimezone string            `json:"owner_timezone"`
	OwnerZoneName string            `json:"owner_zone_name,omitempty" jsonschema:"the zone as the owner says it, for BookMeet's card"`
	Today         string            `json:"today"`
	Meeting       string            `json:"meeting" jsonschema:"the meeting type the open times are for"`
	Minutes       int               `json:"duration_minutes"`
	Checked       bool              `json:"calendar_checked" jsonschema:"false when the owner's calendar could not be read, so busy times may be missing"`
	Days          []showCalendarDay `json:"days"`
	// For the card: the days to draw and the meeting type whose hours to shade.
	Dates     []string `json:"dates"`
	EventType string   `json:"event_type"`
}

func (h *Handler) mcpShowCalendar(ctx context.Context, _ *mcp.CallToolRequest, in showCalendarIn) (*mcp.CallToolResult, showCalendarOut, error) {
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, showCalendarOut{}, err
	}
	now := time.Now().In(o.Loc)
	today := now.Format("2006-01-02")
	date := strings.TrimSpace(in.Date)
	if date == "" {
		date = today
	}
	first, err := time.ParseInLocation("2006-01-02", date, o.Loc)
	if err != nil || date < today || date > now.AddDate(1, 0, 0).Format("2006-01-02") {
		return nil, showCalendarOut{}, errors.New("date must be YYYY-MM-DD, from today (" + today + ") to a year ahead")
	}
	n := in.Days
	if n <= 0 {
		n = 1
	}
	if n > calendarMaxDays {
		return nil, showCalendarOut{}, errors.New("at most 7 days at a time. Ask for one week, then the next")
	}
	var et *ownerEventType
	if slug := strings.TrimSpace(in.EventType); slug != "" {
		var slugs []string
		if et, slugs, err = h.offerType(ctx, o.UserID, slug); err != nil {
			return nil, showCalendarOut{}, err
		}
		if et == nil {
			return nil, showCalendarOut{}, errors.New("event_type must be one of the owner's meeting types: " + strings.Join(slugs, ", "))
		}
	} else if et, err = h.shortestOfferType(ctx, o.UserID); err != nil {
		return nil, showCalendarOut{}, err
	}
	if et == nil {
		return nil, showCalendarOut{}, errors.New("the owner has no meeting type yet, so there are no booking hours to show. They can make one in BookMeet, Event types")
	}
	name := et.Name
	if et.AllTypes {
		_ = h.db.QueryRowContext(ctx, `SELECT name FROM event_types WHERE id = ?`, et.ID).Scan(&name)
	}
	last := first.AddDate(0, 0, n)
	out := showCalendarOut{OwnerTimezone: o.zone(), OwnerZoneName: o.zoneName(), Today: today, Meeting: name, Minutes: et.Minutes, EventType: et.Slug}

	// Busy: the owner's calendars and their BookMeet bookings, as times only.
	var busy []slots.Interval
	if gc := h.getCal(); gc != nil {
		if b, err := gc.FreeBusy(ctx, o.UserID, first, last); err == nil {
			out.Checked = true
			busy = append(busy, b...)
		}
	}
	bookings, err := h.ownerBookingsBetween(ctx, o.UserID, first, last)
	if err != nil {
		return nil, showCalendarOut{}, err
	}
	for _, b := range bookings {
		busy = append(busy, b.iv)
	}
	busy = mergeIntervals(busy)

	// Open: what the availability engine would offer, day by day.
	windows := make([]personallink.Window, n)
	for i := range windows {
		windows[i] = personallink.Window{Start: first.AddDate(0, 0, i), End: first.AddDate(0, 0, i+1)}
	}
	open, err := h.windowsInsideHours(ctx, et.Slug, o.zone(), windows, "")
	if err != nil {
		if errors.Is(err, errCalendarUnavailable) {
			return nil, showCalendarOut{}, errors.New("the owner's calendar could not be checked just now. Try again in a moment")
		}
		return nil, showCalendarOut{}, err
	}

	usual := &ownerSession{h: h, userID: o.UserID, prof: ownerProfile{Name: o.Name, Loc: o.Loc, H24: o.H24}}
	stretch := func(from, to time.Time) string { return o.clock(from) + " to " + o.clock(to) }
	for i := 0; i < n; i++ {
		d0 := first.AddDate(0, 0, i)
		day := showCalendarDay{Date: d0.Format("2006-01-02"), Text: d0.Format("Mon 2 Jan"), Hours: []string{}, Busy: []string{}, Open: []string{}}
		if hrs, err := usual.usualHours(ctx, et.ID, day.Date); err == nil {
			for _, sp := range hrs {
				day.Hours = append(day.Hours, usual.clock(sp[0])+" to "+usual.clock(sp[1]))
			}
		}
		for _, b := range clipToDay(busy, d0, o.Loc) {
			day.Busy = append(day.Busy, usual.clock(b.From)+" to "+usual.clock(b.To))
		}
		for _, w := range open[i] {
			day.Open = append(day.Open, stretch(w.Start, w.End))
		}
		var parts []string
		dayOff := len(day.Hours) == 0
		if dayOff {
			parts = append(parts, "not a day the owner takes meetings")
		} else {
			parts = append(parts, "booking hours "+strings.Join(day.Hours, " and "))
		}
		if len(day.Busy) > 0 {
			parts = append(parts, "busy "+strings.Join(day.Busy, ", "))
		}
		if len(day.Open) > 0 {
			parts = append(parts, name+" can be booked "+strings.Join(day.Open, ", "))
		} else {
			parts = append(parts, "no time open for "+name)
		}
		day.Summary = day.Text + ": " + strings.Join(parts, "; ") + "."
		if dayOff {
			parts[0] = "not a day you take meetings"
		}
		day.OwnerSummary = day.Text + ": " + strings.Join(parts, "; ") + "."
		out.Days = append(out.Days, day)
		out.Dates = append(out.Dates, day.Date)
	}
	return nil, out, nil
}

// mergeIntervals joins intervals that touch or overlap, in order.
func mergeIntervals(ivs []slots.Interval) []slots.Interval {
	sort.Slice(ivs, func(i, j int) bool { return ivs[i].Start.Before(ivs[j].Start) })
	var out []slots.Interval
	for _, iv := range ivs {
		if n := len(out); n > 0 && !iv.Start.After(out[n-1].End) {
			if iv.End.After(out[n-1].End) {
				out[n-1].End = iv.End
			}
			continue
		}
		out = append(out, iv)
	}
	return out
}
