package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/personallink"
)

// Making a personal link from an agent: the Telegram details panel's check (analyse) and its
// Create link tap (createLink), for a caller that is not the owner's own tap.
//
// What a link's windows mean is the owner's own setting ("Allow exceptions to my
// availability"), read here exactly as the Telegram panel reads it; nothing the agent passes
// can widen it. A link that would offer nothing is refused, as the Create tap refuses it.
// The approval paths that need the owner's tap (a direct booking outside hours, booking over
// a clash) are not reachable from here.

type mcpWindowIn struct {
	Date  string `json:"date" jsonschema:"the day, YYYY-MM-DD, in the owner's time zone"`
	Start string `json:"start,omitempty" jsonschema:"HH:MM, 24-hour, in the owner's time zone. Omit start and end when the owner named the day but no times: the owner's usual hours that day are used"`
	End   string `json:"end,omitempty" jsonschema:"HH:MM, 24-hour, in the owner's time zone; 24:00 is not allowed, use 23:59. Omit with start for the owner's usual hours"`
}

type mcpOfferIn struct {
	EventType       string        `json:"event_type,omitempty" jsonschema:"slug of one of the owner's meeting types (list_event_types). Omit it when the owner named no type: the guest then picks from all the owner's meeting types, each where it fits the times"`
	DurationMinutes int           `json:"duration_minutes,omitempty" jsonschema:"when the owner said how long the meeting is (\"one hour\" is 60) but named no meeting type: BookMeet uses their meeting type of that length. Ignored when event_type is given"`
	Windows         []mcpWindowIn `json:"windows" jsonschema:"the times to offer, one entry per day and stretch. Different days can have different times. For one exact time, give a window exactly the meeting's length"`
	ReplacesLinkID  string        `json:"replaces_link_id,omitempty" jsonschema:"to change the offer on an existing link: its link_id. The link keeps its address, so the guest needs nothing new; if they already booked, they can move the meeting within the new times"`
	PlaceQuery      string        `json:"place_query,omitempty" jsonschema:"for an in-person meeting: the place as the owner named it (\"Equator Coffee on Mission\"). The check looks it up and returns place_options"`
	Place           string        `json:"place,omitempty" jsonschema:"for an in-person meeting: the option the owner picked, copied exactly from place_options. Never write an address yourself"`
	AcceptEmpty     bool          `json:"accept_empty_windows,omitempty" jsonschema:"create only: set to true only after the owner agreed to go ahead although some windows offer no time (busy, for example). Without it such a link is not made or changed, so no day is dropped without the owner knowing"`
	RemovePlace     bool          `json:"remove_place,omitempty" jsonschema:"when changing a link: true to take its place off. Otherwise a change keeps the link's place unless a new place is given"`
	OnlyInsideHours bool          `json:"only_inside_my_hours,omitempty" jsonschema:"set to true when the owner wants the link kept to their usual hours: BookMeet trims each window to the times inside them, leaves out a stretch with nothing inside, and no approval is needed. Never trim times yourself"`
	AskOwner        bool          `json:"ask_owner,omitempty" jsonschema:"only for apps that show no BookMeet cards, ignored otherwise. Create only: when some times are outside the owner's usual hours, send the owner the details (Telegram, or email without it) to confirm with their own tap. Only after the owner says yes to asking"`
}

type mcpWindowCheck struct {
	mcpTimeSpan
	// Verdict is what the engine says about this window, as things stand.
	Verdict       string `json:"verdict" jsonschema:"open, partly_outside_hours (only the part inside the owner's hours is offered), outside_hours, beyond_booking_horizon or busy_throughout"`
	VerdictText   string `json:"verdict_text" jsonschema:"for you, the assistant, not shown to the owner: the verdict in a clause about the owner"`
	TimesOffered  int    `json:"times_offered" jsonschema:"how many start times the guest would be offered in this window"`
	NeedsApproval bool   `json:"needs_owner_approval" jsonschema:"this window offers nothing unless the owner allows an exception to their own availability"`
}

type mcpOfferCheck struct {
	OwnerTimezone   string           `json:"owner_timezone"`
	OwnerZoneName   string           `json:"owner_zone_name,omitempty" jsonschema:"the zone as the owner says it, for BookMeet's card"`
	Today           string           `json:"today" jsonschema:"today's date in the owner's zone, YYYY-MM-DD"`
	Meeting         string           `json:"meeting"`
	Minutes         int              `json:"duration_minutes"`
	Windows         []mcpWindowCheck `json:"windows"`
	TimesOffered    int              `json:"times_offered" jsonschema:"start times offered across all windows"`
	CanCreate       bool             `json:"can_create" jsonschema:"create_personal_link will accept this offer as it is"`
	NeedsOwner      bool             `json:"needs_owner_approval" jsonschema:"some times are outside the owner's usual hours: only the owner can confirm them, with their own tap (create_personal_link with ask_owner)"`
	SkippedDays     []string         `json:"skipped_days,omitempty" jsonschema:"days given without times that the owner does not usually work, left out"`
	PlaceOptions    []string         `json:"place_options,omitempty" jsonschema:"places found for place_query; show them to the owner and pass the one they pick as place"`
	Place           string           `json:"place,omitempty" jsonschema:"the confirmed place the link will carry"`
	LeftOut         []string         `json:"left_out,omitempty" jsonschema:"with only_inside_my_hours: stretches asked for that have nothing inside the owner's hours, left out"`
	Limited         bool             `json:"limited_to_hours,omitempty" jsonschema:"the windows here were trimmed to the owner's hours (only_inside_my_hours)"`
	CanHavePlace    bool             `json:"can_have_place,omitempty" jsonschema:"this meeting can be held in person, so place_query is accepted"`
	PlaceUnverified bool             `json:"place_unverified,omitempty" jsonschema:"this server has no place search, so the place is taken as typed and unchecked"`
	EventType       string           `json:"event_type,omitempty" jsonschema:"the meeting type's slug; absent when the guest picks from all the owner's types"`
	GuestName       string           `json:"guest_name,omitempty" jsonschema:"the guest, as given"`
	GuestEmail      string           `json:"guest_email,omitempty"`
	Topic           string           `json:"topic,omitempty"`
	PlaceQuery      string           `json:"place_query,omitempty" jsonschema:"the place as the owner named it"`
	ReplacesLinkID  string           `json:"replaces_link_id,omitempty" jsonschema:"the link this offer changes"`
	Advice          string           `json:"advice" jsonschema:"for you, the assistant, not shown to the owner: what to tell or ask the owner next"`
	OwnerNote       string           `json:"owner_note,omitempty" jsonschema:"the same in the owner's words, for BookMeet's card; empty when the card's buttons say it"`
}

// offerType is one of the owner's meeting types, as the Telegram assistant knows them: every
// active one, shown on the public booking page or not. "Shown on my booking page" decides
// what strangers can pick; the owner can still name a hidden type for one guest.
func (h *Handler) offerType(ctx context.Context, userID, slug string) (*ownerEventType, []string, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, slug, name, duration_minutes, location_type, allow_in_person, max_future_days
		FROM event_types WHERE user_id = ? AND is_active = 1 ORDER BY name`, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("owner event types: %w", err)
	}
	defer rows.Close()
	var found *ownerEventType
	var slugs []string
	for rows.Next() {
		var et ownerEventType
		if err := rows.Scan(&et.ID, &et.Slug, &et.Name, &et.Minutes, &et.LocationType, &et.AllowInPerson, &et.MaxFutureDays); err != nil {
			return nil, nil, err
		}
		slugs = append(slugs, et.Slug)
		if et.Slug == strings.TrimSpace(slug) {
			e := et
			found = &e
		}
	}
	return found, slugs, rows.Err()
}

// shortestOfferType is the type an offer is checked against when the owner named none: the
// shortest of their active types, marked AllTypes and named for what the guest will see.
func (h *Handler) shortestOfferType(ctx context.Context, userID string) (*ownerEventType, error) {
	var et ownerEventType
	err := h.db.QueryRowContext(ctx, `
		SELECT id, slug, duration_minutes, location_type, allow_in_person, max_future_days
		FROM event_types WHERE user_id = ? AND is_active = 1 AND is_public = 1 AND price_cents = 0
		ORDER BY duration_minutes, name LIMIT 1`, userID).
		Scan(&et.ID, &et.Slug, &et.Minutes, &et.LocationType, &et.AllowInPerson, &et.MaxFutureDays)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("owner event types: %w", err)
	}
	et.AllTypes, et.Name = true, anyMeetingType
	return &et, nil
}

// offerTypeOfLength is the owner's meeting type of the given length, for "a one-hour link"
// with no type named: one shown on their booking page first, then by name. None of that
// length is a refusal naming the lengths they have; BookMeet never guesses a nearer one.
func (h *Handler) offerTypeOfLength(ctx context.Context, userID string, minutes int) (*ownerEventType, error) {
	var slug string
	err := h.db.QueryRowContext(ctx, `
		SELECT slug FROM event_types WHERE user_id = ? AND is_active = 1 AND duration_minutes = ?
		ORDER BY is_public DESC, name LIMIT 1`, userID, minutes).Scan(&slug)
	if errors.Is(err, sql.ErrNoRows) {
		have := h.ownerTypeLengths(ctx, userID)
		return nil, ownerRefusal(ctx, fmt.Sprintf("You have no %d-minute meeting type. Tap Meeting type to pick one.", minutes),
			fmt.Errorf("the owner has no %d-minute meeting type. Their types: %s. Ask the owner which to use and pass its slug as event_type", minutes, strings.Join(have, ", ")))
	}
	if err != nil {
		return nil, fmt.Errorf("owner event types: %w", err)
	}
	et, _, err := h.offerType(ctx, userID, slug)
	return et, err
}

// ownerTypeLengths is each of the owner's active meeting types as "Name (N min)", for a
// refusal that names what they have. A read failure gives none; the refusal still stands.
func (h *Handler) ownerTypeLengths(ctx context.Context, userID string) []string {
	rows, err := h.db.QueryContext(ctx, `SELECT name, duration_minutes FROM event_types WHERE user_id = ? AND is_active = 1 ORDER BY duration_minutes, name`, userID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var have []string
	for rows.Next() {
		var n string
		var m int
		if rows.Scan(&n, &m) == nil {
			have = append(have, fmt.Sprintf("%s (%d min)", n, m))
		}
	}
	return have
}

// checkOffer validates the agent's windows exactly as the Telegram panel does and asks the
// engine what each would offer. Errors are worded for the agent to act on.
func (h *Handler) checkOffer(ctx context.Context, o *mcpOwner, in mcpOfferIn) (*mcpOfferCheck, *ownerEventType, []personallink.Window, error) {
	et, slugs, err := h.offerType(ctx, o.UserID, in.EventType)
	if err != nil {
		return nil, nil, nil, err
	}
	if et == nil && strings.TrimSpace(in.EventType) == "" && in.DurationMinutes > 0 {
		// A length but no type: the owner's type of that length, as if it had been named.
		if et, err = h.offerTypeOfLength(ctx, o.UserID, in.DurationMinutes); err != nil {
			return nil, nil, nil, err
		}
	}
	if et == nil && strings.TrimSpace(in.EventType) == "" {
		// No type named: the guest picks. The offer is checked against the shortest type,
		// since a window that fits it offers something.
		if et, err = h.shortestOfferType(ctx, o.UserID); err != nil {
			return nil, nil, nil, err
		}
	}
	if et == nil {
		return nil, nil, nil, fmt.Errorf("event_type must be one of the owner's meeting types: %s", strings.Join(slugs, ", "))
	}
	if len(in.Windows) == 0 {
		return nil, nil, nil, fmt.Errorf("no windows were given. Ask the owner which days and times to offer")
	}
	if len(in.Windows) > ownerMaxWindows {
		return nil, nil, nil, fmt.Errorf("at most %d windows. Ask the owner to narrow it down", ownerMaxWindows)
	}
	now := time.Now()
	today := now.In(o.Loc).Format("2006-01-02")
	horizon := now.In(o.Loc).AddDate(1, 0, 0).Format("2006-01-02")
	at := func(date string, minute int) time.Time {
		d, _ := time.ParseInLocation("2006-01-02", date, o.Loc)
		return time.Date(d.Year(), d.Month(), d.Day(), minute/60, minute%60, 0, 0, o.Loc)
	}
	type win struct {
		date             string
		startMin, endMin int
		start, end       time.Time
	}
	var ws []win
	var skipped []string
	usual := &ownerSession{h: h, userID: o.UserID, prof: ownerProfile{Name: o.Name, Loc: o.Loc, H24: o.H24}}
	for _, w := range in.Windows {
		date := strings.TrimSpace(w.Date)
		if _, err := time.ParseInLocation("2006-01-02", date, o.Loc); err != nil || date < today || date > horizon {
			return nil, nil, nil, fmt.Errorf("window date %q must be YYYY-MM-DD, from today (%s) to a year ahead", w.Date, today)
		}
		if strings.TrimSpace(w.Start) == "" && strings.TrimSpace(w.End) == "" {
			// Days without times: the owner's usual hours that day, and none on a day off,
			// exactly as the Telegram panel fills them (usualHours).
			spans, err := usual.usualHours(ctx, et.ID, date)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("the owner's usual hours could not be read. Ask the owner which times to offer")
			}
			if len(spans) == 0 {
				skipped = append(skipped, at(date, 12*60).Format("Mon 2 Jan"))
			}
			for _, sp := range spans {
				if sp[1]-sp[0] >= et.Minutes {
					ws = append(ws, win{date: date, startMin: sp[0], endMin: sp[1], start: at(date, sp[0]), end: at(date, sp[1])})
				}
			}
			continue
		}
		startMin, ok1 := parseClock(w.Start)
		endMin, ok2 := parseClock(w.End)
		if !ok1 || !ok2 {
			return nil, nil, nil, fmt.Errorf("the window on %s needs start and end as HH:MM, 24-hour, or neither for the owner's usual hours", date)
		}
		if endMin-startMin < et.Minutes {
			return nil, nil, nil, fmt.Errorf("the window on %s is shorter than the %d-minute meeting. Ask the owner for a longer one", date, et.Minutes)
		}
		ws = append(ws, win{date: date, startMin: startMin, endMin: endMin, start: at(date, startMin), end: at(date, endMin)})
	}
	if len(ws) == 0 && len(skipped) > 0 {
		return nil, nil, nil, fmt.Errorf("none of those days are among the owner's usual working days (%s). Ask the owner whether they want to offer them anyway, and at what times", strings.Join(skipped, ", "))
	}
	if len(ws) > ownerMaxWindows {
		return nil, nil, nil, fmt.Errorf("that is more than %d stretches of time. Ask the owner to narrow the days down", ownerMaxWindows)
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i].start.Before(ws[j].start) })
	if !ws[len(ws)-1].end.After(now) {
		return nil, nil, nil, fmt.Errorf("those times have already passed. Ask the owner for later ones")
	}
	windows := make([]personallink.Window, len(ws))
	for i, w := range ws {
		windows[i] = personallink.Window{Start: w.start, End: w.end}
	}

	// In person, as on the Telegram panel: the place is looked up, the owner picks one of
	// the results, and the address always comes from the search, never from the model.
	var placeOptions []string
	place, placeUnverified := "", false
	// A change keeps the link's place unless the owner gives another or takes it off
	// (Maya, 1.55.1): the place was found for the owner when the link was made, so it is
	// not looked up again, and nobody is asked "which place?" twice.
	kept := ""
	if id := strings.TrimSpace(in.ReplacesLinkID); id != "" && !in.RemovePlace {
		if l, err := h.personalLinks().Get(ctx, o.UserID, id); err == nil {
			cur := strings.TrimSpace(l.PlaceAddress)
			p, q := strings.TrimSpace(in.Place), strings.TrimSpace(in.PlaceQuery)
			if cur != "" && (p == cur || (p == "" && (q == "" || q == cur))) {
				kept = cur
			}
		}
	}
	if kept != "" {
		if !et.AllowInPerson {
			return nil, nil, nil, fmt.Errorf("the meeting type %q has no in-person option, and this link has a place. Tell the owner, and ask whether to take the place off (remove_place) or keep the meeting type", et.Name)
		}
		place = kept
	} else if q := strings.TrimSpace(in.PlaceQuery); q != "" {
		if !et.AllowInPerson {
			return nil, nil, nil, fmt.Errorf("the meeting type %q has no in-person option. Tell the owner, and ask whether they want a different meeting type", et.Name)
		}
		if key := strings.TrimSpace(os.Getenv("BOOKMEET_GOOGLE_PLACES_KEY")); key == "" {
			place, placeUnverified = q, true
		} else {
			found, err := searchPlaces(ctx, key, q)
			if err != nil {
				h.logger.WarnContext(ctx, "mcp: place search", "error", err)
			}
			if len(found) > 5 {
				found = found[:5]
			}
			placeOptions = found
			for _, p := range found {
				if p == strings.TrimSpace(in.Place) {
					place = p
				}
			}
		}
	} else if strings.TrimSpace(in.Place) != "" {
		return nil, nil, nil, ownerRefusal(ctx, "Pick the place again: BookMeet can only use a place it found for you.",
			fmt.Errorf("place must come from place_options: pass place_query as well, with the place as the owner named it"))
	}

	// "Limit to available hours": the engine trims the windows, and the rest of the check
	// runs on what is left, so the answer is the same as if those times had been asked for.
	var leftOut []string
	if in.OnlyInsideHours {
		inside, err := h.windowsInsideHours(ctx, et.Slug, o.zone(), windows, place)
		if err != nil {
			if errors.Is(err, errCalendarUnavailable) {
				return nil, nil, nil, fmt.Errorf("the owner's calendar could not be checked just now. Try again in a moment")
			}
			return nil, nil, nil, fmt.Errorf("check availability: %w", err)
		}
		var kept []win
		for i, w := range ws {
			if len(inside[i]) == 0 {
				leftOut = append(leftOut, o.span(w.start, w.end))
			}
			for _, sp := range inside[i] {
				kept = append(kept, win{date: sp.Start.In(o.Loc).Format("2006-01-02"), start: sp.Start, end: sp.End})
			}
		}
		if len(kept) == 0 {
			return nil, nil, nil, fmt.Errorf("none of those times are inside the owner's available hours (%s), so nothing is left to offer. Ask the owner for other times, or whether to offer these anyway (without only_inside_my_hours)", strings.Join(leftOut, "; "))
		}
		if len(kept) > ownerMaxWindows {
			return nil, nil, nil, fmt.Errorf("inside the owner's hours that is more than %d stretches of time. Ask the owner to narrow the days down", ownerMaxWindows)
		}
		ws = kept
		windows = make([]personallink.Window, len(ws))
		for i, w := range ws {
			windows[i] = personallink.Window{Start: w.start, End: w.end}
		}
	}
	normal, exception, err := h.windowSlotCounts(ctx, et.Slug, o.zone(), windows, place)
	if err != nil {
		if errors.Is(err, errCalendarUnavailable) {
			return nil, nil, nil, fmt.Errorf("the owner's calendar could not be checked just now. Try again in a moment")
		}
		return nil, nil, nil, fmt.Errorf("check availability: %w", err)
	}
	// The same rules as the Telegram panel (analyse and the Create tap): times outside the
	// owner's usual hours are flagged, because the owner asked for them explicitly or not at
	// all (days without times got the usual hours). With the exceptions setting on, they
	// need the owner's own confirmation before a link is made, and then the link offers its
	// whole windows. With it off, the owner's hours decide and only the inside part is
	// offered. Nothing the agent passes changes either.
	exceptions := h.assistantExceptions(ctx)
	out := &mcpOfferCheck{OwnerTimezone: o.zone(), OwnerZoneName: o.zoneName(), Today: today, Meeting: et.Name, Minutes: et.Minutes, SkippedDays: skipped, CanHavePlace: et.AllowInPerson, LeftOut: leftOut, Limited: in.OnlyInsideHours,
		PlaceQuery: strings.TrimSpace(in.PlaceQuery), ReplacesLinkID: strings.TrimSpace(in.ReplacesLinkID)}
	if !et.AllTypes {
		out.EventType = et.Slug
	}
	var empty, ownerEmpty []string
	rules, err := h.loadBookableEventType(ctx, et.Slug)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load meeting type: %w", err)
	}
	for i, w := range ws {
		// A window inside the owner's hours that only the minimum notice cuts into is not
		// "outside your hours", and is not worded that way.
		shortNotice := false
		if normal[i] < exception[i] {
			if shortNotice, err = h.onlyShortNotice(ctx, rules, o.UserID, windows[i]); err != nil {
				return nil, nil, nil, fmt.Errorf("check availability: %w", err)
			}
		}
		c := mcpWindowCheck{
			mcpTimeSpan: o.timeSpan(w.start, w.end),
		}
		offered := normal[i]
		if exceptions {
			offered = exception[i]
		}
		c.TimesOffered = offered
		switch {
		case exception[i] == 0:
			c.Verdict, c.VerdictText = "busy_throughout", "the owner is busy the whole time, so nothing can be offered"
		case shortNotice:
			c.Verdict, c.VerdictText = "short_notice", "sooner than the "+noticeWords(rules.MinNoticeMinutes)+" minimum notice the owner requires, in full or in part"
		case normal[i] == 0 && et.MaxFutureDays > 0 && w.date > now.In(o.Loc).AddDate(0, 0, et.MaxFutureDays).Format("2006-01-02"):
			c.Verdict, c.VerdictText = "beyond_booking_horizon", fmt.Sprintf("beyond the %d days ahead the owner takes bookings", et.MaxFutureDays)
		case normal[i] == 0:
			c.Verdict, c.VerdictText = "outside_hours", "outside the times the owner takes meetings"
		case normal[i] < exception[i]:
			c.Verdict, c.VerdictText = "partly_outside_hours", "only part of this is inside the times the owner takes meetings"
		default:
			c.Verdict, c.VerdictText = "open", "open"
		}
		outside := c.Verdict == "short_notice" || c.Verdict == "outside_hours" || c.Verdict == "beyond_booking_horizon" || c.Verdict == "partly_outside_hours"
		c.NeedsApproval = outside && exceptions
		if !exceptions && c.Verdict == "partly_outside_hours" {
			c.VerdictText = "only the part inside the owner's hours will be offered"
		}
		if c.NeedsApproval {
			out.NeedsOwner = true
		}
		if offered == 0 {
			empty = append(empty, c.Text+" ("+c.VerdictText+")")
			ownerEmpty = append(ownerEmpty, c.Text+" ("+ownerVerdictWords(c.Verdict)+")")
		}
		out.TimesOffered += offered
		out.Windows = append(out.Windows, c)
	}
	out.PlaceOptions, out.Place, out.PlaceUnverified = placeOptions, place, placeUnverified
	// Like the Create tap: refused when the link would offer nothing at all, or when an
	// in-person place has not been picked yet.
	out.CanCreate = out.TimesOffered > 0 && !out.NeedsOwner
	needsPlace := strings.TrimSpace(in.PlaceQuery) != "" && place == ""
	hint, ownerHint := "", ""
	if !exceptions {
		for _, c := range out.Windows {
			if c.Verdict == "outside_hours" || c.Verdict == "beyond_booking_horizon" {
				hint = " The owner keeps links to their usual hours (\"Allow exceptions to my availability\" is off in BookMeet, Settings → Assistant), so times outside them are not offered; only the owner can change that."
				ownerHint = " Times outside your usual hours aren't offered because \"Allow exceptions to my availability\" is off (Settings → Assistant)."
				break
			}
		}
	}
	// Advice is the assistant's; OwnerNote says the same to the owner and is all the card
	// shows. Nothing written for the assistant may reach the card (G4).
	switch {
	case needsPlace && len(placeOptions) == 0:
		out.CanCreate = false
		out.Advice = "No place was found for that place_query. Ask the owner to name it more fully (the business and the street or town)."
		out.OwnerNote = "No place was found for that. Tap Place and give the business and the street or town."
	case needsPlace:
		out.CanCreate = false
		out.Advice = "Show the owner the place_options and ask which one; then pass it, copied exactly, as place."
		out.OwnerNote = "Pick the place for this meeting."
	case out.NeedsOwner && out.TimesOffered > 0:
		out.Advice = "Some of these times are outside the owner's usual hours (see verdict_text). Tell the owner which; if they want them anyway, call create_personal_link with ask_owner set to true and they confirm with their own tap, on Telegram or from an email. If they want only the times inside their hours, call again with only_inside_my_hours set to true: BookMeet trims the windows. Or change the times."
		out.OwnerNote = "Some of these times are outside your usual hours."
	case !out.CanCreate:
		out.Advice = "Nothing in these windows can be offered: " + strings.Join(empty, "; ") + ". Ask the owner for other times." + hint
		out.OwnerNote = "None of these times can be offered: " + strings.Join(ownerEmpty, "; ") + ". Change the times." + ownerHint
	case len(empty) > 0:
		out.Advice = "These windows would offer nothing: " + strings.Join(empty, "; ") + ". Tell the owner, and ask whether to go ahead with the rest or change them." + hint
		out.OwnerNote = "These times would offer nothing: " + strings.Join(ownerEmpty, "; ") + "." + ownerHint
	default:
		out.Advice = "Show the owner the windows as their text fields say them, with the meeting and the guest, and create the link once they agree."
	}
	return out, et, windows, nil
}

// ── check_personal_link_offer ────────────────────────────────────────────────

// checkPersonalLinkOfferIn is create_personal_link's arguments with nothing about the guest
// required, so an agent can send the same call twice (once to check, once to create) or
// check times before it knows who the guest is.
type checkPersonalLinkOfferIn struct {
	GuestName  string `json:"guest_name,omitempty" jsonschema:"not needed to check"`
	GuestEmail string `json:"guest_email,omitempty" jsonschema:"not needed to check"`
	Topic      string `json:"topic,omitempty" jsonschema:"not needed to check"`
	mcpOfferIn
}

func (h *Handler) mcpCheckPersonalLinkOffer(ctx context.Context, req *mcp.CallToolRequest, in checkPersonalLinkOfferIn) (*mcp.CallToolResult, mcpOfferCheck, error) {
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, mcpOfferCheck{}, err
	}
	out, _, _, err := h.checkOffer(ctx, o, in.mcpOfferIn)
	if err != nil {
		return nil, mcpOfferCheck{}, err
	}
	// The card starts its draft from these, not from the call's arguments, which an app may
	// not pass to it.
	out.GuestName, out.GuestEmail, out.Topic = strings.TrimSpace(in.GuestName), strings.TrimSpace(in.GuestEmail), strings.TrimSpace(in.Topic)
	if mcpDrawsCards(req) {
		if next := cardNextStep(out, strings.TrimSpace(in.ReplacesLinkID) != ""); next != "" {
			out.Advice = next
		}
	}
	return nil, *out, nil
}

// cardNextStep is what the assistant says under BookMeet's offer card: the owner's next tap,
// as one line that stays true after the owner taps (1.55.4). The card is drawn when the reply
// is written, and the owner may pick a place before reading it, so a line that only asks
// about the place would be out of date by then. Empty when the card has no single next tap.
func cardNextStep(out *mcpOfferCheck, changing bool) string {
	tap := "Create link"
	if changing {
		tap = "Save changes"
	}
	switch {
	case out.Place == "" && len(out.PlaceOptions) > 0:
		return `BookMeet's card shows the owner the places found, as buttons. Tell the owner in one line: "Pick a place on the card, then tap ` + tap + `." Do not list the places or ask in words.`
	case out.CanCreate:
		return `BookMeet's card shows this offer with a ` + tap + ` button. Tell the owner in one line: "Check the card and tap ` + tap + `." Do not ask about anything the card already shows.`
	}
	return ""
}

// ── create_personal_link ─────────────────────────────────────────────────────

type createPersonalLinkIn struct {
	GuestName  string `json:"guest_name,omitempty" jsonschema:"the guest's name as the owner said it; a first name is enough, never ask for a surname. When changing a link, it can be left out"`
	GuestEmail string `json:"guest_email,omitempty" jsonschema:"only if the owner gave it; the guest is asked otherwise"`
	Topic      string `json:"topic,omitempty" jsonschema:"what the meeting is about, a few words in the owner's words; the guest sees it"`
	mcpOfferIn
}

type createPersonalLinkOut struct {
	LinkID        string         `json:"link_id"`
	URL           string         `json:"url" jsonschema:"the address for the owner to send the guest"`
	MessageToSend string         `json:"message_to_send" jsonschema:"a message the owner can paste to the guest"`
	Expires       mcpTimeAt      `json:"expires"`
	Replaced      bool           `json:"replaced,omitempty" jsonschema:"an existing link's offer was changed. It keeps its address, so the guest needs nothing new"`
	Offer         *mcpOfferCheck `json:"offer"`
	EventType     string         `json:"event_type,omitempty" jsonschema:"the meeting type's slug; absent when the guest picks from all the owner's types"`
	// Approval is set instead of a link when only the owner's tap on the card can confirm it.
	Approval *mcpApprovalOut `json:"approval,omitempty" jsonschema:"no link is made yet: the owner approves on the card"`
}

func (h *Handler) mcpCreatePersonalLink(ctx context.Context, req *mcp.CallToolRequest, in createPersonalLinkIn) (*mcp.CallToolResult, createPersonalLinkOut, error) {
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, createPersonalLinkOut{}, err
	}
	if !h.assistantEnabled(ctx) {
		if h.hostedAccount {
			// No switch of their own (assistantEnabled): never send them to a page they lack.
			return nil, createPersonalLinkOut{}, fmt.Errorf("personal links are not switched on for this BookMeet account yet, so a new link would not open")
		}
		return nil, createPersonalLinkOut{}, fmt.Errorf("personal links are switched off, so a new link would not open. The owner can switch the booking assistant on in BookMeet, Settings → Assistant")
	}
	name := strings.TrimSpace(in.GuestName)
	if len(name) > 200 {
		name = name[:200]
	}
	if name == "" && strings.TrimSpace(in.ReplacesLinkID) != "" {
		// A change keeps the guest: nobody needs to say the name again.
		if l, gerr := h.personalLinks().Get(ctx, o.UserID, strings.TrimSpace(in.ReplacesLinkID)); gerr == nil {
			name = l.GuestName
		}
	}
	email := ""
	if e := strings.TrimSpace(in.GuestEmail); e != "" {
		if email, err = normalizeBookerEmail(e); err != nil {
			return nil, createPersonalLinkOut{}, fmt.Errorf("guest_email does not look like an email address. Ask the owner to check it")
		}
	}
	topic := strings.TrimSpace(in.Topic)
	if len(topic) > 200 {
		topic = topic[:200]
	}
	check, et, windows, err := h.checkOffer(ctx, o, in.mcpOfferIn)
	if err != nil {
		return nil, createPersonalLinkOut{}, err
	}
	check.GuestName, check.GuestEmail, check.Topic = name, email, topic
	draws := mcpDrawsCards(req)
	if name == "" {
		if draws {
			// The card asks for the name in its own box; the owner's Create link makes it.
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "No link was made yet: BookMeet's card asks the owner who it is for. Say nothing more; the owner types the name and taps Create link."}}},
				createPersonalLinkOut{Offer: check}, nil
		}
		return nil, createPersonalLinkOut{}, fmt.Errorf("guest_name is missing. Ask the owner who the meeting is with (a first name is enough)")
	}
	// A window that offers nothing is never dropped without the owner knowing (Maya, 1.55.1):
	// the card shows it and the owner's tap goes ahead; an agent passes accept_empty_windows
	// only after asking.
	var emptyDays, ownerEmptyDays []string
	for _, w := range check.Windows {
		if w.TimesOffered == 0 && !w.NeedsApproval {
			emptyDays = append(emptyDays, w.Text+" ("+w.VerdictText+")")
			ownerEmptyDays = append(ownerEmptyDays, w.Text+" ("+ownerVerdictWords(w.Verdict)+")")
		}
	}
	if check.CanCreate && len(emptyDays) > 0 && !in.AcceptEmpty {
		check.CanCreate = draws // the card's tap sends accept_empty_windows
		check.OwnerNote = "Nothing can be booked on " + strings.Join(ownerEmptyDays, "; ") + ". Tap " + map[bool]string{true: "Save changes", false: "Create link"}[strings.TrimSpace(in.ReplacesLinkID) != ""] + " to go ahead without it, or change the times."
		if draws {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Nothing was saved yet: these windows offer no time: " + strings.Join(emptyDays, "; ") + ". BookMeet's card shows the owner, and their tap goes ahead or they change the times. Tell the owner in one line; do not save it yourself."}}},
				createPersonalLinkOut{Offer: check}, nil
		}
		return nil, createPersonalLinkOut{}, ownerRefusal(ctx, "Nothing was saved. "+check.OwnerNote,
			fmt.Errorf("nothing was saved: these windows offer no time: %s. Tell the owner which; only if they say go ahead without them, call again with accept_empty_windows set to true", strings.Join(emptyDays, "; ")))
	}
	if !check.CanCreate && len(check.PlaceOptions) > 0 && check.Place == "" && draws {
		// The place question is the owner's, with the card's buttons (G4): no link yet, and
		// the owner's Create link tap makes it once they have picked.
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "No link was made yet. " + cardNextStep(check, strings.TrimSpace(in.ReplacesLinkID) != "")}}},
			createPersonalLinkOut{Offer: check}, nil
	}
	if !check.CanCreate && check.NeedsOwner && check.TimesOffered > 0 && mcpDrawsCards(req) {
		// The owner confirms the times outside their usual hours with a tap on the card.
		placeName, placeAddr := splitPlace(check.Place)
		ap := issueApproval(&ownerApproval{UserID: o.UserID, Kind: approveLink, Replaces: strings.TrimSpace(in.ReplacesLinkID),
			Link: personallink.CreateParams{UserID: o.UserID, EventTypeID: et.ID, AllTypes: et.AllTypes, GuestName: name, GuestEmail: email, Topic: topic,
				PlaceName: placeName, PlaceAddress: placeAddr, Windows: windows}})
		lines := []string{et.Name}
		var outside []string
		onlyNotice := true
		var spans []mcpTimeSpan
		for _, w := range check.Windows {
			lines = append(lines, w.Text)
			spans = append(spans, w.mcpTimeSpan)
			if w.NeedsApproval {
				outside = append(outside, w.Text)
				onlyNotice = onlyNotice && w.Verdict == "short_notice"
			}
		}
		title, why := "Link for "+name+" with times outside your hours?", "Outside your usual hours: "
		if onlyNotice {
			title, why = "Link for "+name+" with short-notice times?", "Sooner than your minimum notice: "
		}
		return approvalResult(ap, "Allow and create link"), createPersonalLinkOut{Offer: check, Approval: &mcpApprovalOut{
			Ticket: ap.Ticket, Title: title, Lines: lines,
			Why: why + strings.Join(outside, "; ") + ".", Button: "Allow and create link",
			EventType: et.Slug, Spans: spans,
		}}, nil
	}
	if !check.CanCreate && check.NeedsOwner && check.TimesOffered > 0 && in.AskOwner && !mcpDrawsCards(req) {
		return nil, createPersonalLinkOut{}, errors.New(h.askOwnerToConfirmLink(ctx, o, et, name, email, topic, check, windows, strings.TrimSpace(in.ReplacesLinkID)))
	}
	if !check.CanCreate {
		return nil, createPersonalLinkOut{}, ownerRefusal(ctx, strings.TrimSpace("No link was made. "+check.OwnerNote), fmt.Errorf("no link was made. %s", check.Advice))
	}

	placeName, placeAddr := splitPlace(check.Place)
	params := personallink.CreateParams{
		UserID: o.UserID, EventTypeID: et.ID, AllTypes: et.AllTypes, GuestName: name, GuestEmail: email, Topic: topic, Windows: windows,
		PlaceName: placeName, PlaceAddress: placeAddr,
		// The owner's setting, as on Telegram (createLink); not something the agent chose.
		OutsideAvailability: h.assistantExceptions(ctx),
	}
	links := h.personalLinks()
	var l *personallink.Link
	var token string
	replaces := strings.TrimSpace(in.ReplacesLinkID)
	if replaces != "" {
		l, token, err = h.changeLink(ctx, o.UserID, replaces, params)
	} else {
		l, token, err = links.Create(ctx, params)
	}
	switch {
	case errors.Is(err, personallink.ErrLimit):
		words := h.linkLimitWords(ctx)
		return nil, createPersonalLinkOut{}, ownerRefusal(ctx, words, errors.New(words)) // the sentence only (spec, step 1)
	case errors.Is(err, personallink.ErrNotFound):
		return nil, createPersonalLinkOut{}, fmt.Errorf("no personal link with id %q to replace. Call list_personal_links to find it", replaces)
	case errors.Is(err, personallink.ErrNotBookable):
		return nil, createPersonalLinkOut{}, fmt.Errorf("that link was cancelled, so it cannot be changed. Make a new link instead (omit replaces_link_id)")
	case errors.Is(err, personallink.ErrInvalid):
		return nil, createPersonalLinkOut{}, fmt.Errorf("those times cannot be offered (they may have passed). Ask the owner for the times again")
	case err != nil:
		return nil, createPersonalLinkOut{}, fmt.Errorf("create personal link: %w", err)
	}
	url := strings.TrimRight(h.publicURL(), "/") + "/i/" + token
	lead := "a new link for " + l.GuestName
	if replaces != "" {
		lead = "new times on " + l.GuestName + "'s link (same address)"
	}
	h.agentDid(ctx, req, o, fmt.Sprintf("%s, %s: %s.\n\n%s", lead, et.Name, offerWords(o, l), url),
		fmt.Sprintf("the owner made %s, %s, offering %s.", lead, et.Name, offerWords(o, l)))
	return nil, createPersonalLinkOut{
		LinkID: l.ID, URL: url, MessageToSend: "Here's a link to grab a time with me: " + url,
		Expires:  mcpTimeAt{At: rfc3339OrEmpty(l.ExpiresAt), Text: o.when(l.ExpiresAt)},
		Replaced: replaces != "", Offer: check, EventType: slugUnlessAll(et),
	}, nil
}

func (h *Handler) addAssistantCreateTools(s *mcp.Server) {
	mcp.AddTool(s, withCard(&mcp.Tool{
		Name:  "check_personal_link_offer",
		Title: "Check times before making a booking link",
		Description: "Check the days and times the owner wants to offer one guest against their availability, before making the link. " +
			"Use it when the owner wants to see first or the days are unclear; when the guest and times are clear, call create_personal_link directly, which runs the same check. " +
			"In apps that show BookMeet's card, the card has the owner's buttons: change the meeting type, days, times or place, allow times outside their hours, create the link, or discard it; you are told what they tapped. Pass guest_name when you know it, or the card asks the owner for the name. " +
			"Pass dates and clock times in the owner's own time zone; each window comes back with its weekday and date written out, so you can confirm with the owner that the days are right. " +
			"Takes the same arguments as create_personal_link. Says per window how many times the guest would be offered, and whether a window is outside the owner's hours, beyond how far ahead they take bookings, or busy throughout. Changes nothing.",
		Annotations: toolReadOnly,
	}), h.mcpCheckPersonalLinkOffer)

	mcp.AddTool(s, withCard(&mcp.Tool{
		Name:  "create_personal_link",
		Title: "Make a booking link for one guest",
		Description: "Make a booking link for one guest: an invite to pick from the times the owner gives (\"send times to Alex for Monday to Wednesday\"), in person at a place or anywhere else. It is single use, limited to the windows given, and returns its address and a message for the owner to send. " +
			"When the owner has named the guest and the days and times, call it directly: it checks the offer itself. If any day is unclear, check_personal_link_offer first and confirm with the owner. " +
			"If some times are outside the owner's usual hours, an app that shows BookMeet's card gets an approval card with an \"Allow and create link\" button in the chat: that tap is the owner's approval, so do not ask them to approve in words first. " +
			"Refuses an offer with nothing in it. " +
			"For a meeting in person or at a named place, pass place_query; the place is set on the link, never by a new meeting type. In apps that show BookMeet's card the owner picks from the places found with its buttons; otherwise ask in one line which of the place_options, and pass the one they pick as place. " +
			"To change an existing link's offer, pass replaces_link_id: the link keeps its address. Never send the link to the guest yourself; the owner sends it.",
		Annotations: toolWrites,
	}), h.mcpCreatePersonalLink)
}

// askOwnerToConfirmLink puts the Telegram details panel for this link in front of the owner,
// with its Allow and Create link buttons, because some of its times are outside their usual
// hours and only they can confirm that. The agent's call makes nothing; the owner's taps do.
func (h *Handler) askOwnerToConfirmLink(ctx context.Context, o *mcpOwner, et *ownerEventType, name, email, topic string, check *mcpOfferCheck, windows []personallink.Window, replaces string) string {
	if h.ownerTelegramSession(ctx, o.UserID) == nil {
		placeName, placeAddr := splitPlace(check.Place)
		return h.emailLinkApproval(ctx, o, et, personallink.CreateParams{UserID: o.UserID, EventTypeID: et.ID, AllTypes: et.AllTypes, GuestName: name, GuestEmail: email, Topic: topic,
			PlaceName: placeName, PlaceAddress: placeAddr, Windows: windows}, replaces, check)
	}
	draft := make([]draftWindow, 0, len(windows))
	for _, w := range windows {
		s, e := w.Start.In(o.Loc), w.End.In(o.Loc)
		draft = append(draft, draftWindow{Date: s.Format("2006-01-02"), Start: s.Hour()*60 + s.Minute(), End: e.Hour()*60 + e.Minute()})
	}
	h.assistantRun(o.UserID, func(ctx context.Context) {
		s := h.ownerTelegramSession(ctx, o.UserID)
		if s == nil {
			return
		}
		if old := s.openDraft(ctx); old != nil {
			s.retirePanel(ctx, old, "Replaced by a newer panel.")
		}
		d := &ownerDraft{GuestName: name, GuestEmail: email, EventTypeID: et.ID, AllTypes: et.AllTypes, Topic: topic, Windows: draft,
			Place: check.Place, PlaceUnverified: check.PlaceUnverified, ReplacesLinkID: replaces}
		if check.Place != "" {
			d.PlaceQuery = check.Place
		}
		s.analyse(ctx, d)
		s.say(ctx, fmt.Sprintf("Your AI app asked for a link for %s with some times outside your usual hours. Tap \"Allow outside my hours\", then \"Create link\", if you want it.", name))
		if err := s.showPanel(ctx, d); err != nil {
			h.logger.ErrorContext(ctx, "mcp: show panel to owner", "error", err)
		}
		s.remember(ctx, "event", fmt.Sprintf("Through a connected AI app, the owner asked for a link for %s with times outside their usual hours. The details panel is waiting for their tap.", name))
	})
	return "no link is made yet. Some times are outside the owner's usual hours, so the owner has been sent the details on Telegram to confirm with their own tap. list_personal_links will show the link once they do; they get the address there"
}

// splitPlace is a confirmed place as name and address: the same split the Telegram panel
// makes (placeParts).
func splitPlace(place string) (name, address string) {
	if place == "" {
		return "", ""
	}
	name = place
	if i := strings.Index(place, ", "); i > 0 {
		name = place[:i]
	}
	return name, place
}

// slugUnlessAll is the type's slug to pass back as event_type, or "" when the link lets the
// guest pick from all the owner's types.
func slugUnlessAll(et *ownerEventType) string {
	if et == nil || et.AllTypes {
		return ""
	}
	return et.Slug
}
