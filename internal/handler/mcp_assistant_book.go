package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/booking"
)

// book_for_guest is the Telegram assistant's "Book it" (bookDirect) for an outside agent: one
// exact time, for a guest whose email the owner gave, booked as the owner's own invitation
// (OwnerInvited lifts the per-guest limits that stop guests over-booking themselves). It goes
// through createBookingForSlugWith like every booking. What it never does is the Allow tap:
// a time outside the owner's hours, or over something on their calendar, is refused and the
// agent is told only which of the two it was, never what is on the calendar.

type bookForGuestIn struct {
	GuestName  string `json:"guest_name" jsonschema:"the guest's name as the owner said it; a first name is enough"`
	GuestEmail string `json:"guest_email" jsonschema:"the guest's email, as the owner gave it; the invitation goes there"`
	EventType  string `json:"event_type" jsonschema:"slug of one of the owner's meeting types (list_event_types)"`
	Date       string `json:"date" jsonschema:"the day, YYYY-MM-DD, in the owner's time zone"`
	Time       string `json:"time" jsonschema:"the start, HH:MM 24-hour, in the owner's time zone"`
	AskOwner   bool   `json:"ask_owner,omitempty" jsonschema:"only for apps that show no BookMeet cards, ignored otherwise. If the time is outside the owner's hours or notice, or the calendar is in the way: send the owner the details (Telegram, or email without it) to allow it with their own tap. Only after the owner says yes to asking"`
}

type bookForGuestOut struct {
	BookingID  string    `json:"booking_id" jsonschema:"pass to get_booking, reschedule_booking or cancel_booking"`
	GuestName  string    `json:"guest_name"`
	Meeting    string    `json:"meeting"`
	When       mcpTimeAt `json:"when"`
	Ends       mcpTimeAt `json:"ends"`
	Where      string    `json:"where"`
	Invitation string    `json:"invitation" jsonschema:"for you, the assistant, not shown to the owner: whether and how the guest is being invited, in words"`
	// OwnerInvitation is the same for BookMeet's card, to the owner.
	OwnerInvitation string `json:"owner_invitation" jsonschema:"the same in the owner's words, for BookMeet's card"`
	ManageURL       string `json:"manage_url,omitempty" jsonschema:"the booking's own page, where the guest can reschedule or cancel; for the owner to pass on if they want"`
	// Approval is set instead of a booking when only the owner's tap on the card can book it.
	Approval *mcpApprovalOut `json:"approval,omitempty" jsonschema:"nothing is booked yet: the owner approves on the card"`
}

func (h *Handler) mcpBookForGuest(ctx context.Context, req *mcp.CallToolRequest, in bookForGuestIn) (*mcp.CallToolResult, bookForGuestOut, error) {
	o, err := h.mcpAssistantOwner(ctx)
	if err != nil {
		return nil, bookForGuestOut{}, err
	}
	name := strings.TrimSpace(in.GuestName)
	if name == "" || len(name) > 200 {
		return nil, bookForGuestOut{}, fmt.Errorf("guest_name is missing. Ask the owner who the meeting is with")
	}
	email, err := normalizeBookerEmail(strings.TrimSpace(in.GuestEmail))
	if err != nil {
		return nil, bookForGuestOut{}, fmt.Errorf("guest_email is missing or does not look like an email address. Without one, make a personal link instead (create_personal_link with a window exactly the meeting's length)")
	}
	et, slugs, err := h.offerType(ctx, o.UserID, in.EventType)
	if err != nil {
		return nil, bookForGuestOut{}, err
	}
	if et == nil {
		return nil, bookForGuestOut{}, fmt.Errorf("event_type must be one of the owner's meeting types: %s", strings.Join(slugs, ", "))
	}
	day, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(in.Date), o.Loc)
	minute, ok := parseClock(in.Time)
	if err != nil || !ok {
		return nil, bookForGuestOut{}, fmt.Errorf("date must be YYYY-MM-DD and time HH:MM, 24-hour, both in the owner's zone (%s)", o.zone())
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, o.Loc)
	if !start.After(time.Now()) {
		return nil, bookForGuestOut{}, fmt.Errorf("%s has already passed. Ask the owner for a later time", o.when(start))
	}

	b, err := h.createBookingForSlugWith(ctx, et.Slug, start,
		booking.Attendee{Name: name, Email: email, IANATimezone: o.zone()},
		nil, bookingExtras{OwnerInvited: true})
	if errors.Is(err, errSlotUnavailable) || errors.Is(err, booking.ErrDoubleBooked) {
		v := h.timeVerdictFor(ctx, et.Slug, et.Minutes, start, "", o.UserID)
		switch {
		case v.Unknown:
			return nil, bookForGuestOut{}, directBookingError(ctx, o, start, errCalendarUnavailable)
		case v.SameStart:
			return nil, bookForGuestOut{}, ownerRefusal(ctx, "Nothing was booked. Another BookMeet booking starts at "+o.when(start)+", and nothing can book over that.",
				fmt.Errorf("nothing was booked: the owner already has something at %s, another BookMeet booking starting at that exact moment, which nothing can book over. Ask for another time", o.when(start)))
		case v.free():
			return nil, bookForGuestOut{}, directBookingError(ctx, o, start, err)
		}
		exceptions := h.assistantExceptions(ctx)
		switch {
		case exceptions && mcpDrawsCards(req):
			// Only the owner can allow it, with a tap on the card.
			ap := &ownerApproval{UserID: o.UserID, Kind: approveDirect}
			ap.Direct.Slug, ap.Direct.Name, ap.Direct.Email, ap.Direct.Start, ap.Direct.Shown = et.Slug, name, email, start, v
			res, appr := h.directApproval(o, et.Name, et.Minutes, ap)
			return res, bookForGuestOut{Approval: appr}, nil
		case exceptions && in.AskOwner && !mcpDrawsCards(req):
			// Not an error the agent can fix, but nothing was booked by this call either.
			return nil, bookForGuestOut{}, errors.New(h.askOwnerToBookDirect(ctx, o, et, name, email, strings.TrimSpace(in.Date), minute, start))
		}
		advice := "Ask for another time, or offer a few with create_personal_link"
		switch {
		case !exceptions:
			advice = "Their setting \"Allow exceptions to my availability\" (BookMeet, Settings → Assistant) is off, so it cannot be booked even with their approval"
		case !mcpDrawsCards(req):
			advice = "Only the owner can book it anyway: if they want to, call again with ask_owner set to true and they get the details, on Telegram or by email, to approve with their own tap"
		}
		owner := "Nothing was booked. " + strings.Join(v.ownerReasons(), " ")
		if !exceptions {
			owner += " \"Allow exceptions to my availability\" is off (Settings → Assistant), so it can't be booked anyway."
		}
		return nil, bookForGuestOut{}, ownerRefusal(ctx, owner, fmt.Errorf("nothing was booked: %s. %s", v.agentReason(o.when(start)), advice))
	}
	if err != nil {
		return nil, bookForGuestOut{}, directBookingError(ctx, o, start, err)
	}
	out := h.bookedView(ctx, o, b, name, email)
	h.agentDid(ctx, req, o, fmt.Sprintf("Booked: %s\n%s\nWhen: %s to %s\nEmail: %s\n%s", name, et.Name, out.When.Text, o.clock(b.EndAt), email, out.Invitation),
		fmt.Sprintf("the owner booked %s (%s) for %s, %s.", name, email, et.Name, out.When.Text))
	return nil, *out, nil
}

// directApproval is the card for one exact time that only the owner's tap can book: it says
// every reason the time would not book, and the tap waives those and no others.
func (h *Handler) directApproval(o *mcpOwner, meeting string, minutes int, ap *ownerApproval) (*mcp.CallToolResult, *mcpApprovalOut) {
	issueApproval(ap)
	d := ap.Direct
	why := strings.Join(d.Shown.ownerReasons(), " ")
	if d.Shown.Clash {
		why += " Anything already there stays on your calendar; moving it is up to you."
	}
	return approvalResult(ap, "Book anyway"), &mcpApprovalOut{
		Ticket: ap.Ticket, Title: "Book " + d.Name + " anyway?",
		Lines: []string{meeting, o.when(d.Start), d.Email}, Why: why, Button: "Book anyway",
		EventType: d.Slug, Spans: []mcpTimeSpan{o.timeSpan(d.Start, d.Start.Add(time.Duration(minutes)*time.Minute))},
	}
}

// directBookingError words a refused direct booking for an agent: the category only, never
// what is on the calendar.
func directBookingError(ctx context.Context, o *mcpOwner, start time.Time, err error) error {
	var answerErr *answerError
	owner := func(words string, e error) error { return ownerRefusal(ctx, "Nothing was booked. "+words, e) }
	switch {
	case errors.Is(err, errCalendarClash), errors.Is(err, booking.ErrDoubleBooked):
		return owner("You already have something at "+o.when(start)+".", fmt.Errorf("nothing was booked: the owner already has something at %s. Ask for another time, or offer a few with create_personal_link", o.when(start)))
	case errors.Is(err, errSlotUnavailable), errors.Is(err, errNoHostAvailable):
		return owner(o.when(start)+" is outside the times you take meetings.", fmt.Errorf("nothing was booked: %s is outside the times the owner takes meetings (their hours, notice or booking horizon). get_available_slots shows what is open", o.when(start)))
	case errors.Is(err, errCalendarUnavailable):
		return owner("Your calendar couldn't be checked just now. Try again in a moment.", fmt.Errorf("the owner's calendar could not be checked just now, so nothing was booked. Try again in a moment"))
	case errors.As(err, &answerErr):
		return owner("This meeting type asks the guest questions, so send them your booking page instead.", fmt.Errorf("that meeting type has required questions for the guest, so it cannot be booked for them. Nothing was booked; send the guest the booking page instead"))
	case errors.Is(err, errPaymentRequired):
		return owner("This meeting type takes payment, so the guest books it on your booking page.", fmt.Errorf("that meeting type takes payment, so the guest has to book it on the booking page. Nothing was booked"))
	case errors.Is(err, booking.ErrEmailThrottled):
		return owner("Too many bookings for that email just now. Try again later.", fmt.Errorf("too many bookings for that email just now. Nothing was booked; try again later"))
	case errors.Is(err, booking.ErrBookingLimitReached):
		return owner("That guest has reached the booking limit for this meeting type.", fmt.Errorf("that guest has reached a booking limit on this meeting type. Nothing was booked"))
	}
	return fmt.Errorf("book for guest: %w", err)
}

// bookedView is a booking in the owner's words, with the manage link.
func (h *Handler) bookedView(ctx context.Context, o *mcpOwner, b *booking.Booking, name, email string) *bookForGuestOut {
	out := &bookForGuestOut{
		BookingID: b.ID, GuestName: name, Meeting: h.eventTypeNames(ctx, o.UserID)[b.EventTypeID],
		When:  mcpTimeAt{At: rfc3339OrEmpty(b.StartAt), Text: o.when(b.StartAt)},
		Ends:  mcpTimeAt{At: rfc3339OrEmpty(b.EndAt), Text: o.when(b.EndAt)},
		Where: locationWord(b.LocationType),
	}
	if b.PhysicalLocation != "" {
		out.Where = b.PhysicalLocation
	}
	// Claim an invitation only when one will arrive (guestWillBeEmailed): BookMeet's email
	// set up, or the host's calendar invites.
	switch {
	case b.InviteDelivery == booking.InviteByNone:
		out.Invitation = "It is on the owner's calendar. This meeting type sends the guest no invitation, so the owner should tell them."
		out.OwnerInvitation = "It's on your calendar. This meeting type sends the guest no invitation, so tell them yourself."
	case h.guestWillBeEmailed(ctx, b):
		out.Invitation = "It is on the owner's calendar, and the guest's calendar invitation is on its way to " + email + "."
		out.OwnerInvitation = "It's on your calendar, and the guest's invitation is on its way to " + email + "."
	default:
		out.Invitation = "It is on the owner's calendar, but no invitation email will reach the guest (email is not set up), so the owner should tell them."
		out.OwnerInvitation = "It's on your calendar, but no invitation email will reach the guest (email is not set up), so tell them yourself."
	}
	if tok, err := h.bookingSvc.IssueManageToken(ctx, b.ID); err == nil {
		out.ManageURL = strings.TrimRight(h.publicURL(), "/") + "/manage/" + tok
	} else {
		h.logger.ErrorContext(ctx, "mcp: manage link", "error", err)
	}
	return out
}

func (h *Handler) addAssistantBookTools(s *mcp.Server) {
	mcp.AddTool(s, withCard(&mcp.Tool{
		Name:  "book_for_guest",
		Title: "Book a guest at one exact time",
		Description: "Book one exact time for a named guest whose email the owner gave, as the owner's own invitation, with no link. " +
			"The guest gets the calendar invitation. Pass the date and time in the owner's own time zone. " +
			"Refuses a time outside the owner's hours or over something on their calendar, and says which. " +
			"Without the guest's email, use create_personal_link with a window exactly the meeting's length instead.",
		Annotations: toolWrites,
	}), h.mcpBookForGuest)
}

// ── handing a decision to the owner's own tap ───────────────────────────────

// ownerTelegramSession is the owner's Telegram assistant session, when they have a bot and a
// linked chat; nil otherwise.
func (h *Handler) ownerTelegramSession(ctx context.Context, userID string) *ownerSession {
	bot, _ := h.getTelegram()
	if bot == nil {
		return nil
	}
	chatID, linked := h.telegramChatOf(ctx, userID)
	if !linked {
		return nil
	}
	s, err := h.newOwnerSession(ctx, bot, userID, chatID)
	if err != nil {
		h.logger.WarnContext(ctx, "mcp: owner session", "error", err)
		return nil
	}
	return s
}

// askOwnerToBookDirect puts Telegram's details panel for a direct booking in front of the
// owner: the same panel, with its Allow and Book it buttons, that they would get by asking
// the bot themselves. The agent's call books nothing; the owner's taps do. It returns the
// message for the agent.
func (h *Handler) askOwnerToBookDirect(ctx context.Context, o *mcpOwner, et *ownerEventType, name, email, date string, minute int, start time.Time) string {
	if !h.assistantExceptions(ctx) {
		return fmt.Sprintf("nothing was booked: %s does not book as things stand, and their setting \"Allow exceptions to my availability\" (BookMeet, Settings → Assistant) is off, so it cannot be booked even with their approval", o.when(start))
	}
	if h.ownerTelegramSession(ctx, o.UserID) == nil {
		return h.emailDirectApproval(ctx, o, et, name, email, start)
	}
	h.assistantRun(o.UserID, func(ctx context.Context) {
		s := h.ownerTelegramSession(ctx, o.UserID)
		if s == nil {
			return
		}
		if old := s.openDraft(ctx); old != nil {
			s.retirePanel(ctx, old, "Replaced by a newer panel.")
		}
		d := &ownerDraft{GuestName: name, GuestEmail: email, EventTypeID: et.ID, Direct: true, BookDate: date, BookMinute: minute}
		s.analyse(ctx, d)
		s.say(ctx, fmt.Sprintf("Your AI app asked to book %s at a time that does not book as things stand. Tap Book anyway if you want it.", name))
		if err := s.showPanel(ctx, d); err != nil {
			h.logger.ErrorContext(ctx, "mcp: show panel to owner", "error", err)
		}
		s.remember(ctx, "event", fmt.Sprintf("Through a connected AI app, the owner asked to book %s at %s, which does not book as things stand. The details panel is waiting for their tap.", name, o.when(start)))
	})
	return fmt.Sprintf("nothing is booked yet. %s does not book as things stand, so the owner has been sent the details on Telegram to book anyway with their own tap. get_booking or list_bookings will show it once they do", o.when(start))
}

// guestWillBeEmailed reports whether anything about this booking will reach the guest's
// inbox: Bookmeet's own email when it is set up, or the host's calendar inviting them.
func (h *Handler) guestWillBeEmailed(ctx context.Context, b *booking.Booking) bool {
	if h.isEmailEnabled() {
		return true
	}
	if b.InviteDelivery != "" && b.InviteDelivery != booking.InviteByCalendar {
		return false
	}
	var n int
	_ = h.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM calendar_connections WHERE user_id = ? AND is_destination = 1`, b.HostID).Scan(&n)
	return n > 0
}
