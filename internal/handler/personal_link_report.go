package handler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/personallink"
	"github.com/calnode/calnode/internal/telegram"
)

// What the owner hears about a personal link without asking: that it ran out unused, or has
// no times left to offer. Both go to Telegram, once per link, with a button to offer new
// times. (What a guest left in the chat on the link page was reported from here too; that
// is parked with Live Chat, see docs/parked/live-chat.md.)

const (
	linkSweepEvery = time.Minute
	// A link that ran out longer ago than this is not announced: the owner connecting
	// Telegram late should not be met with a pile of old news.
	ranOutNewsFor = 3 * 24 * time.Hour
	// How long a details panel that was created, cancelled or abandoned is kept.
	draftKeptFor = 14 * 24 * time.Hour
	// How often, in sweeps, open links are counted for times left. Each count asks the
	// scheduling engine (and the owner's calendar), so this is slower than the sweep itself.
	emptyCheckEvery = 10
)

// StartPersonalLinkSweep watches for links that ran out or have nothing left to offer and
// tells their owners, and tidies old details panels.
func (h *Handler) StartPersonalLinkSweep(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(linkSweepEvery)
		defer ticker.Stop()
		for tick := 0; ; tick++ {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.sweepRanOut(ctx)
				if tick%emptyCheckEvery == 0 {
					h.sweepEmptyLinks(ctx)
				}
				if tick%60 == 0 {
					h.tidyDrafts(ctx)
				}
			}
		}
	}()
}

// sweepRanOut tells owners about links that passed their expiry without a booking.
func (h *Handler) sweepRanOut(ctx context.Context) {
	ids, err := h.personalLinks().RanOut(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "personal link sweep: ran out", "error", err)
		return
	}
	for _, id := range ids {
		h.tellRanOut(ctx, id)
	}
}

// tellRanOut sends the owner one message about a link that ran out unused: which meeting,
// how far the guest got, and a button to make a new one. Once per link.
func (h *Handler) tellRanOut(ctx context.Context, linkID string) {
	links := h.personalLinks()
	l, err := links.ByID(ctx, linkID) // reading it is what marks it expired
	if err != nil {
		return
	}
	// At most one notice per link (spec step 4): "ran out" is off unless the owner turned
	// it on, and never follows a "no times left" already sent for the same link.
	if l.Status != personallink.StatusExpired || time.Since(l.ExpiresAt) > ranOutNewsFor || !h.assistantEnabled(ctx) ||
		!l.EmptyToldAt.IsZero() || !h.linkNoticeOn(ctx, l.UserID, noticeRanOut) {
		_, _ = links.MarkExpiryTold(ctx, l.ID) // nothing to announce
		return
	}
	bot, _ := h.getTelegram()
	chatID, linked := h.telegramChatOf(ctx, l.UserID)
	if bot == nil || !linked {
		return // nowhere to send it yet; it goes out once there is, while it is still news
	}
	s, err := h.newOwnerSession(ctx, bot, l.UserID, chatID)
	if err != nil {
		h.logger.WarnContext(ctx, "personal link sweep: session", "error", err)
		return
	}
	if first, err := links.MarkExpiryTold(ctx, l.ID); err != nil || !first {
		return
	}
	first := firstName(l.GuestName)
	var got string
	switch {
	case l.LastOpenedAt.IsZero():
		got = first + " never opened it."
	case l.GuestEmail == "":
		got = first + " opened it but did not give an email."
	case !l.DetailsDone:
		got = first + " gave an email (" + l.GuestEmail + ") and stopped there."
	default:
		got = first + " saw the times (email " + l.GuestEmail + ") but did not pick one."
	}
	kind := "meeting"
	if et := s.typeByID(l.EventTypeID); et != nil {
		kind = et.Name
	}
	text := fmt.Sprintf("%s's link ran out without a booking\n%s", l.GuestName, kind)
	if len(l.Windows) > 0 {
		a, z := l.Windows[0].Start.In(s.prof.Loc), l.Windows[len(l.Windows)-1].End.In(s.prof.Loc)
		text += " · offered " + a.Format("Mon 2 Jan")
		if a.Format("2006-01-02") != z.Format("2006-01-02") {
			text += " to " + z.Format("Mon 2 Jan")
		}
	}
	text += "\n\n" + got + "\n\n" + noticeOffHint
	markup := telegram.Markup{{{Text: "New link for " + first, Data: "l|n|" + l.ID}}}
	if _, err := bot.Send(ctx, chatID, text, markup); err != nil {
		h.logger.WarnContext(ctx, "personal link sweep: tell owner", "error", err)
		return
	}
	s.remember(ctx, "event", fmt.Sprintf("%s's link (%s) ran out without a booking. %s", l.GuestName, kind, got))
}

// sweepEmptyLinks tells owners about open links that have nothing left to offer, before a
// guest finds that out: the calendar filled, or the times passed.
func (h *Handler) sweepEmptyLinks(ctx context.Context) {
	if !h.assistantEnabled(ctx) {
		return
	}
	links := h.personalLinks()
	ids, err := links.OpenUnbooked(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "personal link sweep: open links", "error", err)
		return
	}
	for _, id := range ids {
		l, err := links.ByID(ctx, id)
		if err != nil || !l.Active() {
			continue
		}
		res, err := h.personalLinkSlots(ctx, l, "UTC")
		if err != nil {
			continue // the calendar did not answer; look again next time
		}
		if len(res.Slots) == 0 {
			h.tellLinkEmpty(ctx, l)
		}
	}
}

// tellLinkEmpty tells the owner, once per link, that it has no open times left, with a
// button to offer new ones.
func (h *Handler) tellLinkEmpty(ctx context.Context, l *personallink.Link) {
	bot, _ := h.getTelegram()
	chatID, linked := h.telegramChatOf(ctx, l.UserID)
	if bot == nil || !linked {
		return // nowhere to send it; the guest's side still works
	}
	if !h.linkNoticeOn(ctx, l.UserID, noticeEmpty) {
		return // switched off; checked each sweep, so switching it back on still tells them
	}
	links := h.personalLinks()
	if first, err := links.MarkEmptyTold(ctx, l.ID); err != nil || !first {
		return
	}
	s, err := h.newOwnerSession(ctx, bot, l.UserID, chatID)
	if err != nil {
		return
	}
	first := firstName(l.GuestName)
	kind := "meeting"
	if et := s.typeByID(l.EventTypeID); et != nil {
		kind = et.Name
	}
	text := fmt.Sprintf("%s's link has no open times left\n%s", l.GuestName, kind)
	if len(l.Windows) > 0 {
		a, z := l.Windows[0].Start.In(s.prof.Loc), l.Windows[len(l.Windows)-1].End.In(s.prof.Loc)
		text += " · offered " + a.Format("Mon 2 Jan")
		if a.Format("2006-01-02") != z.Format("2006-01-02") {
			text += " to " + z.Format("Mon 2 Jan")
		}
	}
	// When the switch is what hides the times, the fix is the owner's, and it is one tap away.
	settingHides := false
	if !l.OutsideAvailability && !h.assistantExceptions(ctx) {
		withRule := *l
		withRule.OutsideAvailability = true
		if res, err := h.personalLinkSlots(ctx, &withRule, "UTC"); err == nil && len(res.Slots) > 0 {
			settingHides = true
		}
	}
	if settingHides {
		text += fmt.Sprintf("\n\nIts times are outside your usual availability, and exceptions are switched off, so it offers nothing. %s hasn't seen that yet.", first)
	} else {
		text += fmt.Sprintf("\n\nEverything it offered is now busy or past. %s hasn't seen that yet.", first)
	}
	if settingHides {
		if h.canOpenSettingsAssistant(ctx, l.UserID) {
			text += "\nTurn on \"Allow exceptions to my availability\" in Settings → Assistant and this link offers its times again, or tap below to offer new ones."
		} else {
			// A page this person cannot open is never named (spec step 4).
			text += "\nTap below to offer new times."
		}
	}
	text += "\n\n" + noticeOffHint
	markup := telegram.Markup{{{Text: "New times for " + first, Data: "l|n|" + l.ID}}}
	if _, err := bot.Send(ctx, chatID, text, markup); err != nil {
		h.logger.WarnContext(ctx, "personal link: tell owner it is empty", "error", err)
		return
	}
	s.remember(ctx, "event", fmt.Sprintf("%s's link (%s) has no open times left.", l.GuestName, kind))
}

// The owner's switches for link notices (Settings → Notifications, "To you").
const (
	noticeEmpty  = "notify_link_empty"
	noticeRanOut = "notify_link_ran_out"
)

// noticeOffHint ends every link notice: where to turn it off. Notifications is a page
// every person can open, hosted or not.
const noticeOffHint = "Turn these messages off in Settings → Notifications."

// linkNoticeOn reads one of the owner's link-notice switches. If it cannot be read the
// notice is not sent: silence is the safer failure.
func (h *Handler) linkNoticeOn(ctx context.Context, userID, which string) bool {
	var on int
	q := `SELECT notify_link_empty FROM users WHERE id = ?`
	if which == noticeRanOut {
		q = `SELECT notify_link_ran_out FROM users WHERE id = ?`
	}
	if err := h.db.QueryRowContext(ctx, q, userID).Scan(&on); err != nil {
		return false
	}
	return on != 0
}

// canOpenSettingsAssistant reports whether this person sees Settings → Assistant, where the
// exceptions switch is. The same rule as the menu (frontend/src/lib/settings-nav.ts): admins;
// on a hosted account only while BookMeet's assistant is ready for it.
func (h *Handler) canOpenSettingsAssistant(ctx context.Context, userID string) bool {
	var admin, owner int
	if err := h.db.QueryRowContext(ctx, `SELECT is_admin, is_owner FROM users WHERE id = ?`, userID).Scan(&admin, &owner); err != nil {
		return false
	}
	if admin == 0 && owner == 0 {
		return false
	}
	return !h.hostedAccount || h.assistantReady(ctx)
}

// tapNewLink starts a new link for the guest of one that ran out or has nothing left to
// offer. The owner is shown the old offer to change, or asked for new times; nothing is
// created until they tap Create.
func (s *ownerSession) tapNewLink(ctx context.Context, linkID string) string {
	l, err := s.h.personalLinks().Get(ctx, s.userID, linkID)
	if err != nil {
		return "That link is no longer there."
	}
	first := firstName(l.GuestName)
	res := s.toolChangeLink(ctx, l)
	switch {
	case strings.HasPrefix(res, "The panel is on screen"):
		s.say(ctx, "Here is the old offer. Tell me what to change, or adjust it with the buttons.")
	case strings.HasPrefix(res, "error"):
		return first + "'s link was used to book, so there is nothing to replace."
	default:
		s.say(ctx, fmt.Sprintf("Which days and times should I offer %s now?", first))
	}
	s.remember(ctx, "event", fmt.Sprintf("The owner asked for a new link for %s to replace their old one. When they give the days and times, call show_details with guest_name %q.", l.GuestName, l.GuestName))
	return ""
}

// tidyDrafts removes details panels that are finished with. An open one that has sat
// untouched that long is abandoned: its buttons would act on an offer nobody remembers.
func (h *Handler) tidyDrafts(ctx context.Context) {
	if _, err := h.db.ExecContext(ctx, `DELETE FROM assistant_drafts WHERE updated_at < ?`,
		time.Now().Add(-draftKeptFor).UTC().Format(time.RFC3339)); err != nil {
		h.logger.WarnContext(ctx, "assistant: tidy drafts", "error", err)
	}
}

// conflictsText names what is in the way of a time, for the owner: “Dentist” (1:30 PM to
// 2:30 PM). Empty when nothing could be named.
func conflictsText(v timeVerdict, loc *time.Location, clock func(time.Time) string) string {
	var parts []string
	for i, c := range v.Conflicts {
		if i == 3 {
			parts = append(parts, "more")
			break
		}
		parts = append(parts, fmt.Sprintf("“%s” (%s to %s)", c.Title, clock(c.Start.In(loc)), clock(c.End.In(loc))))
	}
	return strings.Join(parts, " and ")
}

// assistantExceptions reports whether the owner lets the assistant make exceptions to their
// availability at all. On, it still asks each time; off, the option is never offered.
func (h *Handler) assistantExceptions(ctx context.Context) bool {
	var on int
	if err := h.db.QueryRowContext(ctx, `SELECT assistant_exceptions FROM server_settings WHERE id = 1`).Scan(&on); err != nil {
		return true
	}
	return on != 0
}
