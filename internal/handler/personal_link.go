package handler

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/booking"
	"github.com/calnode/calnode/internal/personallink"
)

// Personal booking links: the two places a link meets the shared cores.
//
//   - personalLinkSlots is computeSlots narrowed to the link's windows.
//   - bookPersonalLink is createBookingForSlug behind the link's single-use guard.
//
// Neither re-implements availability or booking. The windows are a filter applied to what
// the engine already decided is bookable, never a second opinion about what is free - so a
// guest cannot be offered, or talk an assistant into, a time outside them.

// errOutsidePersonalLinkWindows is returned when a booking is asked for at a time the link
// does not offer.
var errOutsidePersonalLinkWindows = errors.New("that time is not one this link offers")

// personalLinks returns the link store. It is built per call because the encryption key is
// set after the handler is constructed; the service itself holds no state worth keeping.
func (h *Handler) personalLinks() *personallink.Service {
	s := personallink.New(h.db, h.encKey)
	// The plan's limit on active links, asked by the store itself inside the transaction
	// that would add one: every way of making a link goes through here.
	s.SetLimit(func(ctx context.Context) int { return h.planNow(ctx).Limits.ActiveLinks })
	return s
}

// personalLinkEventType returns the slug and length of the link's event type.
func (h *Handler) personalLinkEventType(ctx context.Context, l *personallink.Link) (slug string, minutes int, err error) {
	err = h.db.QueryRowContext(ctx,
		`SELECT slug, duration_minutes FROM event_types WHERE id = ?`, l.EventTypeID).Scan(&slug, &minutes)
	if err != nil {
		return "", 0, errEventTypeNotFound
	}
	return slug, minutes, nil
}

// personalLinkSlots returns the bookable times inside the link's windows, in tzName.
//
// It asks for none of the optional outputs: like every agent-facing caller, the assistant
// that presents these is handed bookable times only (see slotsWanted).
func (h *Handler) personalLinkSlots(ctx context.Context, l *personallink.Link, tzName string) (slotsResult, error) {
	if !l.Active() {
		return slotsResult{Slots: []slotJSON{}, Hosts: map[string]map[string]string{}}, nil
	}
	slug, _, err := h.personalLinkEventType(ctx, l)
	if err != nil {
		return slotsResult{}, err
	}
	return h.linkSlotsFor(ctx, l, slug, tzName)
}

// linkSlotsFor is the one place a link's windows meet the scheduling engine: the times the
// meeting type slug can start inside the link's windows, in tzName. It does not ask whether
// the link is still open, because a guest moving the booking they made through it is
// offered the same times.
func (h *Handler) linkSlotsFor(ctx context.Context, l *personallink.Link, slug, tzName string) (slotsResult, error) {
	if len(l.Windows) == 0 {
		return slotsResult{Slots: []slotJSON{}, Hosts: map[string]map[string]string{}}, nil
	}
	// Ask the engine for a day either side of the windows and filter exactly afterwards.
	// The range is in dates and the windows are instants; a day of slack keeps a window
	// that crosses midnight in the booker's zone from losing its edge.
	first, last := l.Windows[0].Start, l.Windows[0].End
	for _, w := range l.Windows {
		if w.End.After(last) {
			last = w.End
		}
	}
	from := first.UTC().AddDate(0, 0, -1)
	if today := time.Now().UTC().Truncate(24 * time.Hour); from.Before(today) {
		from = today
	}
	want := slotsWanted{}
	if l.PlaceAddress != "" {
		// The same switch the booking page flips when a guest picks in person: in-person
		// buffers, and drive time measured to the confirmed address.
		want.InPerson, want.Location = true, l.PlaceAddress
	}
	// An exception the owner allowed on this link: their hours, notice and booking horizon
	// are set aside inside its windows. Their calendar and bookings are not.
	want.OwnerException = h.linkException(ctx, l)
	want.OwnerArranged = true // the owner chose these dates; their booking horizon is not for them
	res, err := h.computeSlots(ctx, slug, tzName,
		from.Format("2006-01-02"), last.UTC().AddDate(0, 0, 1).Format("2006-01-02"), want)
	if errors.Is(err, errBadDateRange) {
		// Every window has passed, or lies beyond the engine's one-year reach: nothing to offer.
		return slotsResult{Slots: []slotJSON{}, Hosts: map[string]map[string]string{}}, nil
	}
	if err != nil {
		return slotsResult{}, err
	}
	kept := make([]slotJSON, 0, len(res.Slots))
	for _, s := range res.Slots {
		start, err1 := time.Parse(time.RFC3339, s.Start)
		end, err2 := time.Parse(time.RFC3339, s.End)
		if err1 == nil && err2 == nil && l.Covers(start, end) {
			kept = append(kept, s)
		}
	}
	res.Slots = kept
	return res, nil
}

// linkException reports whether a link's windows are the hours for its meeting: it was made
// so, or the owner allows exceptions now. Read each time rather than only when the link was
// made, so turning the setting on fixes a link already sent.
func (h *Handler) linkException(ctx context.Context, l *personallink.Link) bool {
	return l.OutsideAvailability || h.assistantExceptions(ctx)
}

// windowSlotCounts says, for each window an owner wants to offer, how many times the engine
// would offer inside it as things stand, and how many with the owner's own rules set aside.
// The difference is what an exception would add; zero in both means they are busy throughout.
func (h *Handler) windowSlotCounts(ctx context.Context, slug, tzName string, windows []personallink.Window, place string) (normal, exception []int, err error) {
	normal, exception = make([]int, len(windows)), make([]int, len(windows))
	if len(windows) == 0 {
		return normal, exception, nil
	}
	first, last := windows[0].Start, windows[0].End
	for _, w := range windows {
		if w.Start.Before(first) {
			first = w.Start
		}
		if w.End.After(last) {
			last = w.End
		}
	}
	from := first.UTC().AddDate(0, 0, -1)
	if today := time.Now().UTC().Truncate(24 * time.Hour); from.Before(today) {
		from = today
	}
	want := slotsWanted{OwnerArranged: true} // as personalLinkSlots asks
	if place != "" {
		want.InPerson, want.Location = true, place
	}
	for pass, counts := range [][]int{normal, exception} {
		want.OwnerException = pass == 1
		res, err := h.computeSlots(ctx, slug, tzName, from.Format("2006-01-02"), last.UTC().AddDate(0, 0, 1).Format("2006-01-02"), want)
		if errors.Is(err, errBadDateRange) {
			continue // the whole range is beyond how far ahead the owner takes bookings
		}
		if err != nil {
			return nil, nil, err
		}
		for _, slot := range res.Slots {
			start, err1 := time.Parse(time.RFC3339, slot.Start)
			end, err2 := time.Parse(time.RFC3339, slot.End)
			if err1 != nil || err2 != nil {
				continue
			}
			for i, w := range windows {
				if !start.Before(w.Start) && !end.After(w.End) {
					counts[i]++
				}
			}
		}
	}
	return normal, exception, nil
}

// onlyShortNotice reports whether a window the rules cut into is inside the host's hours,
// so that the minimum notice is the thing in the way and "outside your hours" would be
// wrong.
func (h *Handler) onlyShortNotice(ctx context.Context, et *bookableEventType, hostID string, w personallink.Window) (bool, error) {
	if !w.Start.Before(time.Now().Add(time.Duration(et.MinNoticeMinutes) * time.Minute)) {
		return false, nil
	}
	return h.hostAvailableAt(ctx, hostID, et.ID, w.Start, w.End)
}

// bookPersonalLink books startAt through the link, once.
//
// The link is claimed before the booking is attempted and released if the attempt fails, so
// two requests for the same link cannot both reach the booking core. outsideWindows is for
// a time the guest suggested and the owner approved; it skips the window check and nothing
// else - the time still has to be bookable.
func (h *Handler) bookPersonalLink(ctx context.Context, l *personallink.Link, startAt time.Time, organizer booking.Attendee, outsideWindows bool) (*booking.Booking, error) {
	return h.bookPersonalLinkWith(ctx, l, startAt, organizer, outsideWindows, false)
}

// timeVerdict says why a time would not book as things stand, for the owner's eyes only.
// More than one can be true: a time can be outside the owner's hours and clash as well.
type timeVerdict struct {
	Outside bool // outside the owner's hours, notice or booking horizon
	Clash   bool // something on the owner's calendar, or another Bookmeet booking, is there
	Unknown bool // the calendar could not be checked
	// Which rules make it Outside (see timeRules), and the minimum notice in minutes.
	Rules     timeRules
	MinNotice int
	// BufferOnly: nothing is at the time itself; it is inside the buffer kept around
	// something on the calendar.
	BufferOnly bool
	// SameStart: another Bookmeet booking starts at that very instant. Nothing can waive it.
	SameStart bool
	// Conflicts names what is in the way, when it can be named. The titles come from the
	// owner's own calendar and are for the owner alone: never the guest, never a model,
	// never stored.
	Conflicts []timeConflict
}

type timeConflict struct {
	Title string
	Start time.Time
	End   time.Time
}

func (v timeVerdict) free() bool { return !v.Outside && !v.Clash && !v.Unknown }

// note is the short marker that goes on a button.
func (v timeVerdict) note() string {
	var parts []string
	if v.Outside {
		if v.Rules.TooSoon && !v.Rules.OutsideHours {
			parts = append(parts, "inside your minimum notice")
		} else {
			parts = append(parts, "outside your hours")
		}
	}
	switch {
	case v.Clash && len(v.Conflicts) > 0:
		parts = append(parts, "clashes with "+v.Conflicts[0].Title)
	case v.Clash:
		parts = append(parts, "clashes with your calendar")
	case v.Unknown:
		parts = append(parts, "calendar not checked")
	}
	if len(parts) == 0 {
		return ""
	}
	return " · " + strings.Join(parts, ", ")
}

// timeVerdictFor is the verdict on one start time for an event type: would it book, and if
// not, why and over what. The same rule about who may see the answer applies.
func (h *Handler) timeVerdictFor(ctx context.Context, slug string, minutes int, startAt time.Time, place, ownerID string) timeVerdict {
	startAt = startAt.UTC()
	endAt := startAt.Add(time.Duration(minutes) * time.Minute)
	// The checks do not depend on who is asking, only on the time.
	organizer := booking.Attendee{Name: "Guest", Email: "guest@example.invalid"}
	var err error
	var v timeVerdict
	// First against the owner's own rules; then with those waived, so a time that is
	// outside their hours is still checked against their calendar.
	_, params, err := h.planBooking(ctx, slug, startAt, organizer, nil, bookingExtras{PhysicalLocation: place, OwnerInvited: true})
	switch {
	case err == nil:
	case errors.Is(err, errCalendarClash):
		v.Clash = true
	case errors.Is(err, errSlotUnavailable), errors.Is(err, errNoHostAvailable):
		v.Outside = true
		_, params, err = h.planBooking(ctx, slug, startAt, organizer, nil, bookingExtras{PhysicalLocation: place, OwnerInvited: true, OutsideRules: true})
		switch {
		case err == nil:
		case errors.Is(err, errCalendarClash):
			v.Clash = true
		default:
			v.Unknown = true
		}
	default:
		v.Unknown = true
	}
	h.explainVerdict(ctx, slug, startAt, endAt, &v)
	hosts := params.HostIDs
	if len(hosts) == 0 {
		hosts = []string{ownerID}
	}
	// Another Bookmeet booking in the way is a clash too, and one that can be named.
	if overlaps, err := h.bookingSvc.Overlapping(ctx, hosts, startAt, endAt); err == nil {
		for _, o := range overlaps {
			v.Clash, v.BufferOnly = true, false
			v.SameStart = v.SameStart || o.StartAt.Equal(startAt)
			title := o.EventTypeName
			if o.GuestName != "" {
				title += " with " + o.GuestName
			}
			v.Conflicts = append(v.Conflicts, timeConflict{Title: title, Start: o.StartAt, End: o.EndAt})
		}
	}
	// What is on the calendar then, by name, where the provider can say.
	if cal := h.getCal(); v.Clash && cal != nil {
		for _, hostID := range hosts {
			for _, e := range cal.BusyEvents(ctx, hostID, startAt, endAt) {
				if e.Start.Before(endAt) && e.End.After(startAt) {
					v.Conflicts = append(v.Conflicts, timeConflict{Title: e.Title, Start: e.Start, End: e.End})
				}
			}
		}
	}
	return v
}

// explainVerdict fills in the detail behind Outside and Clash, from the same checks the
// booking core makes. On any lookup failure the verdict stays as general as it was.
func (h *Handler) explainVerdict(ctx context.Context, slug string, startAt, endAt time.Time, v *timeVerdict) {
	if !v.Outside && !v.Clash {
		return
	}
	et, err := h.loadBookableEventType(ctx, slug)
	if err != nil {
		return
	}
	hosts, err := h.resolveEventTypeHosts(ctx, et.ID)
	if err != nil {
		return
	}
	candidates, required, optional := resolveBookingHostPool(hosts, et.RoutingMode)
	if len(candidates) == 0 {
		return
	}
	if v.Outside {
		et.MaxFutureDays = 0 // as planBooking does for a meeting the owner arranged
		v.MinNotice = et.MinNoticeMinutes
		if broken, err := h.timeRulesBroken(ctx, et, et.RoutingMode, candidates, required, startAt, endAt); err == nil {
			v.Rules = broken
		}
	}
	if v.Clash && et.BufferBeforeMinutes+et.BufferAfterMinutes > 0 {
		et.BufferBeforeMinutes, et.BufferAfterMinutes = 0, 0
		if _, _, err := h.calendarFreeHosts(ctx, et, candidates, required, optional, startAt, endAt); err == nil {
			v.BufferOnly = true
		}
	}
}

func (h *Handler) bookPersonalLinkWith(ctx context.Context, l *personallink.Link, startAt time.Time, organizer booking.Attendee, outsideWindows, ownerApproved bool) (*booking.Booking, error) {
	slug, minutes, err := h.personalLinkEventType(ctx, l)
	if err != nil {
		return nil, err
	}
	return h.bookLinkType(ctx, l, slug, minutes, startAt, organizer, nil, outsideWindows, ownerApproved)
}

// bookLinkType books one meeting type through the link, once. Every way of booking a
// personal link ends here: the guest on the link's page, and the owner's own tap.
func (h *Handler) bookLinkType(ctx context.Context, l *personallink.Link, slug string, minutes int, startAt time.Time, organizer booking.Attendee, answers []booking.Answer, outsideWindows, ownerApproved bool) (*booking.Booking, error) {
	startAt = startAt.UTC()
	if !outsideWindows && !l.Covers(startAt, startAt.Add(time.Duration(minutes)*time.Minute)) {
		return nil, errOutsidePersonalLinkWindows
	}
	if organizer.Name == "" {
		organizer.Name = l.GuestName
	}
	if organizer.Email == "" {
		organizer.Email = l.GuestEmail
	}

	links := h.personalLinks()
	if err := links.Claim(ctx, l.ID); err != nil {
		return nil, err
	}
	b, err := h.createBookingForSlugWith(ctx, slug, startAt, organizer, answers, bookingExtras{
		PhysicalLocation: l.PlaceAddress,
		PersonalLinkID:   l.ID,
		OwnerInvited:     true,                    // the owner made this link for this guest
		OutsideRules:     h.linkException(ctx, l), // the link's windows are the hours for this meeting
		OwnerApproved:    ownerApproved,
		OverBookings:     ownerApproved,
	})
	// The link's own bookkeeping must finish even when the guest's request is gone (a
	// dropped connection cancels ctx): a link left claimed would refuse the guest, and a
	// booking the link does not point at would escape the link's times.
	done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err != nil {
		if relErr := links.Release(done, l.ID); relErr != nil {
			// The link stays claimed until the stale-claim timeout frees it. Not fatal, but
			// it means a guest who retries in the next two minutes is told the link is busy.
			h.logger.ErrorContext(ctx, "personal link: release after failed booking", "link", l.ID, "error", relErr)
		}
		return nil, err
	}
	if err := links.MarkBooked(done, l.ID, b.ID); err != nil {
		// The booking exists and stands. The link is left claimed, which still refuses a
		// second booking; what is lost is the pointer from the link to its booking.
		h.logger.ErrorContext(ctx, "personal link: mark booked", "link", l.ID, "booking", b.ID, "error", err)
	}
	return b, nil
}

// anyMeetingType is what the owner is shown for a link the guest picks the type on.
const anyMeetingType = "Any meeting type"

// linkMeetingName is the meeting a link is for, in the owner's words.
func linkMeetingName(l *personallink.Link, typeName string) string {
	if l.AllTypes {
		return anyMeetingType
	}
	return typeName
}

// changeLink changes what a link offers and keeps its address, returning the token the
// guest already has.
func (h *Handler) changeLink(ctx context.Context, userID, id string, p personallink.CreateParams) (*personallink.Link, string, error) {
	links := h.personalLinks()
	l, err := links.Change(ctx, userID, id, p)
	if err != nil {
		return nil, "", err
	}
	token, err := links.Token(ctx, userID, id)
	if err != nil {
		return nil, "", err
	}
	return l, token, nil
}

// windowsInsideHours trims each window to what the owner's availability offers on its own,
// with no exception: for every window, the stretches of back-to-back times computeSlots
// gives inside it. A window with nothing inside comes back empty. This is "Limit to
// available hours" on the card and on the Telegram panel: the engine does the trimming, and
// a link made from the result needs no approval.
func (h *Handler) windowsInsideHours(ctx context.Context, slug, tzName string, windows []personallink.Window, place string) ([][]personallink.Window, error) {
	out := make([][]personallink.Window, len(windows))
	if len(windows) == 0 {
		return out, nil
	}
	first, last := windows[0].Start, windows[0].End
	for _, w := range windows {
		if w.Start.Before(first) {
			first = w.Start
		}
		if w.End.After(last) {
			last = w.End
		}
	}
	from := first.UTC().AddDate(0, 0, -1)
	if today := time.Now().UTC().Truncate(24 * time.Hour); from.Before(today) {
		from = today
	}
	want := slotsWanted{OwnerArranged: true} // as personalLinkSlots asks, and no exception
	if place != "" {
		want.InPerson, want.Location = true, place
	}
	res, err := h.computeSlots(ctx, slug, tzName, from.Format("2006-01-02"), last.UTC().AddDate(0, 0, 1).Format("2006-01-02"), want)
	if errors.Is(err, errBadDateRange) {
		return out, nil // all of it is beyond how far ahead the owner takes bookings
	}
	if err != nil {
		return nil, err
	}
	type span struct{ start, end time.Time }
	var slots []span
	for _, slot := range res.Slots {
		start, err1 := time.Parse(time.RFC3339, slot.Start)
		end, err2 := time.Parse(time.RFC3339, slot.End)
		if err1 == nil && err2 == nil {
			slots = append(slots, span{start, end})
		}
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].start.Before(slots[j].start) })
	for i, w := range windows {
		for _, sl := range slots {
			if sl.start.Before(w.Start) || sl.end.After(w.End) {
				continue
			}
			if n := len(out[i]); n > 0 && !sl.start.After(out[i][n-1].End) {
				if sl.end.After(out[i][n-1].End) {
					out[i][n-1].End = sl.end
				}
				continue
			}
			out[i] = append(out[i], personallink.Window{Start: sl.start, End: sl.end})
		}
	}
	return out, nil
}

// linkType is one meeting type a guest can book through a link.
type linkType struct {
	ID      string
	Slug    string
	Name    string
	Minutes int
}

// personalLinkTypes lists the meeting types the link offers. One named: that type, while it
// is active. None named: every active, public, free type of the owner's (and, for a link
// that carries a place, only those that can be held in person). Empty means the link can no
// longer be read as the owner meant it.
func (h *Handler) personalLinkTypes(ctx context.Context, l *personallink.Link) ([]linkType, error) {
	query, args := `SELECT id, slug, name, duration_minutes FROM event_types WHERE id = ? AND user_id = ? AND is_active = 1 AND price_cents = 0`, []any{l.EventTypeID, l.UserID}
	if l.AllTypes {
		query = `SELECT id, slug, name, duration_minutes FROM event_types
			WHERE user_id = ? AND is_active = 1 AND is_public = 1 AND price_cents = 0`
		args = []any{l.UserID}
		if l.PlaceAddress != "" {
			query += ` AND allow_in_person = 1`
		}
		query += ` ORDER BY display_order, name, slug`
	}
	rows, err := h.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("personal link types: %w", err)
	}
	defer rows.Close()
	var out []linkType
	for rows.Next() {
		var t linkType
		if err := rows.Scan(&t.ID, &t.Slug, &t.Name, &t.Minutes); err != nil {
			return nil, fmt.Errorf("personal link types: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// personalLinksAllowed says whether an account may use personal links at all. Every plan
// may: what a plan limits is how many are active at once, which the link store checks
// when one would be added (personalLinks, plan_limits.go). A link already made keeps
// working on any plan.
func (h *Handler) personalLinksAllowed(_ context.Context, _ string) bool {
	return true
}
