package handler

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/calnode/calnode/internal/booking"
	"github.com/calnode/calnode/internal/i18n"
	"github.com/calnode/calnode/internal/personallink"
)

// A personal link, from the guest's side.
//
// The link opens the standard booking page, limited to the times its owner offered. It
// takes one booking at a time. The guest's way back to that booking is the link plus a
// private key, sent in the confirmation email and the calendar invitation:
//
//	/i/{token}                  pick a meeting type, or the booking page when there is one
//	/i/{token}/t/{slug}         the booking page for one type
//	/i/{token}/t/{slug}/slots   that type's times inside the link's windows
//	/i/{token}/book             book
//	/i/{token}/k/{key}          the booking: move it within the link's times, or cancel it
//	/i/{token}/k/{key}/slots    the times it can move to
//
// The key is the booking's manage token, so one secret per booking does both jobs and
// moving or cancelling runs through the manage endpoints, which hold a link's booking to
// the link's times whichever address it is reached by. Without the key the link can only
// book. Nothing here decides availability: every time comes from linkSlotsFor, which asks
// computeSlots.

// linkGuest is what a request on a link resolves to.
type linkGuest struct {
	link  *personallink.Link
	token string
	owner string // the owner's name, for "ask <owner>"
}

// linkNotice is why a link cannot be booked right now.
type linkNotice int

const (
	linkOK      linkNotice = iota
	linkBooked             // it has its one booking
	linkClosed             // ran out, cancelled or replaced
	linkChanged            // its times or meeting types can no longer be read
)

// linkFromRequest finds the link in the URL. An unknown link is written as a 404 and
// nil returned.
func (h *Handler) linkFromRequest(w http.ResponseWriter, r *http.Request) *linkGuest {
	token := r.PathValue("token")
	l, err := h.personalLinks().ByToken(r.Context(), token)
	if errors.Is(err, personallink.ErrNotFound) || (err == nil && !h.personalLinksAllowed(r.Context(), l.UserID)) {
		http.Error(w, "Page not found", http.StatusNotFound)
		return nil
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "personal link: load", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return nil
	}
	g := &linkGuest{link: l, token: token}
	_ = h.db.QueryRowContext(r.Context(), `SELECT name FROM users WHERE id = ?`, l.UserID).Scan(&g.owner)
	return g
}

// linkAfterCancel gives a used link back when the booking made through it has been
// cancelled (one active booking per link: it can book again while it lasts), and returns
// the link as it now stands. Every reader of a link's state goes through it, so a cancel
// by any route (the guest's key, the Bookings page, the Personal links page) shows the
// same way.
func (h *Handler) linkAfterCancel(ctx context.Context, l *personallink.Link) *personallink.Link {
	if l.Status != personallink.StatusBooked || l.BookingID == "" {
		return l
	}
	b, err := h.bookingSvc.Get(ctx, l.BookingID)
	if err != nil || b.Status != "cancelled" {
		return l
	}
	if err := h.personalLinks().Reopen(ctx, l.ID, l.BookingID); err != nil {
		return l
	}
	if fresh, err := h.personalLinks().ByID(ctx, l.ID); err == nil {
		return fresh
	}
	return l
}

// linkStanding says whether the link can take a booking now, and gives a used link back
// first when the booking made through it has been cancelled.
func (h *Handler) linkStanding(ctx context.Context, g *linkGuest) (linkNotice, []linkType) {
	l := h.linkAfterCancel(ctx, g.link)
	g.link = l
	// A claim nobody finished (the guest's connection dropped mid-booking) does not close
	// the link: Claim takes it again, so the page offers it again.
	abandoned := l.ClaimAbandoned(time.Now())
	switch {
	case l.Status == personallink.StatusBooked || (l.Status == personallink.StatusClaiming && !abandoned):
		return linkBooked, nil
	case !l.Active() && !abandoned:
		return linkClosed, nil
	}
	types, err := h.personalLinkTypes(ctx, l)
	if err != nil || len(types) == 0 || len(l.Windows) == 0 {
		if err != nil {
			h.logger.ErrorContext(ctx, "personal link: types", "error", err)
		}
		return linkChanged, nil
	}
	return linkOK, types
}

func (g *linkGuest) base() string { return "/i/" + url.PathEscape(g.token) }

// renderLinkNotice shows the guest why the link does not book, in their language, and
// never anything about the owner's availability.
func (h *Handler) renderLinkNotice(w http.ResponseWriter, r *http.Request, g *linkGuest, n linkNotice) {
	loc := h.resolveLocale(r)
	title, text := loc.T("personal_link_closed_title"), fmt.Sprintf(loc.T("personal_link_ask_owner"), g.owner)
	switch n {
	case linkBooked:
		title, text = loc.T("personal_link_booked_title"), loc.T("personal_link_booked_text")
	case linkChanged:
		title = loc.T("personal_link_changed_title")
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	h.renderDirectory(w, r, directoryPageData{Title: title, Notice: text, Initial: firstRune(g.owner), SecretAddress: true})
}

// LinkPage is the address the owner sends: GET /i/{token}.
func (h *Handler) LinkPage(w http.ResponseWriter, r *http.Request) {
	g := h.linkFromRequest(w, r)
	if g == nil {
		return
	}
	if err := h.personalLinks().MarkOpened(r.Context(), g.link.ID); err != nil {
		h.logger.WarnContext(r.Context(), "personal link: mark opened", "error", err)
	}
	n, types := h.linkStanding(r.Context(), g)
	if n != linkOK {
		h.renderLinkNotice(w, r, g, n)
		return
	}
	if len(types) == 1 {
		h.renderLinkBookPage(w, r, g, types[0], false)
		return
	}
	loc := h.resolveLocale(r)
	items := make([]directoryItem, 0, len(types))
	for _, t := range types {
		items = append(items, directoryItem{Slug: t.Slug, Name: t.Name, Meta: durationLabel(t.Minutes, loc),
			Href: g.base() + "/t/" + url.PathEscape(t.Slug)})
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	h.renderDirectory(w, r, directoryPageData{
		Title:    g.owner,
		Subtitle: fmt.Sprintf(loc.T("directory_person_subtitle"), g.owner),
		Initial:  firstRune(g.owner),
		Items:    items,
		// The address is the link itself.
		SecretAddress: true,
	})
}

// LinkTypePage is the booking page for one of the link's types: GET /i/{token}/t/{slug}.
func (h *Handler) LinkTypePage(w http.ResponseWriter, r *http.Request) {
	g := h.linkFromRequest(w, r)
	if g == nil {
		return
	}
	n, types := h.linkStanding(r.Context(), g)
	if n != linkOK {
		h.renderLinkNotice(w, r, g, n)
		return
	}
	for _, t := range types {
		if t.Slug == r.PathValue("slug") {
			h.renderLinkBookPage(w, r, g, t, len(types) > 1)
			return
		}
	}
	h.renderLinkNotice(w, r, g, linkChanged)
}

func (h *Handler) renderLinkBookPage(w http.ResponseWriter, r *http.Request, g *linkGuest, t linkType, picker bool) {
	l := g.link
	mode := &bookPageLink{
		SlotsURL:   g.base() + "/t/" + url.PathEscape(t.Slug) + "/slots",
		BookURL:    g.base() + "/book",
		GuestName:  l.GuestName,
		GuestEmail: l.GuestEmail,
		Place:      l.PlaceAddress,
		// The calendar reaches as far as the link's last window, whatever the type's own
		// booking horizon: the owner chose these dates.
		MaxFutureDays: int(time.Until(l.ExpiresAt).Hours()/24) + 2,
	}
	if picker {
		mode.BackURL = g.base()
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	h.renderBookPage(w, r, t.Slug, mode)
}

// linkTypeFor returns the link's type with this slug, or nil.
func (h *Handler) linkTypeFor(ctx context.Context, l *personallink.Link, slug string) *linkType {
	types, err := h.personalLinkTypes(ctx, l)
	if err != nil {
		return nil
	}
	for i := range types {
		if types[i].Slug == slug {
			return &types[i]
		}
	}
	return nil
}

// writeLinkSlots answers a slots request from the booking or manage page with the link's
// times for one type, narrowed to the days the page asked for.
func (h *Handler) writeLinkSlots(w http.ResponseWriter, r *http.Request, l *personallink.Link, slug string) {
	tzName := r.URL.Query().Get("tz")
	if tzName == "" {
		tzName = "UTC"
	}
	zone, err := time.LoadLocation(tzName)
	if err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid tz: "+tzName)
		return
	}
	res, err := h.linkSlotsFor(r.Context(), l, slug, tzName)
	switch {
	case errors.Is(err, errEventTypeNotFound):
		h.writeError(w, http.StatusNotFound, "event type not found")
		return
	case errors.Is(err, errInvalidTimezone):
		h.writeError(w, http.StatusBadRequest, "invalid tz: "+tzName)
		return
	case err != nil:
		h.logger.ErrorContext(r.Context(), "personal link slots", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	kept := make([]slotJSON, 0, len(res.Slots))
	for _, s := range res.Slots {
		start, err := time.Parse(time.RFC3339, s.Start)
		if err != nil {
			continue
		}
		day := start.In(zone).Format("2006-01-02")
		if (from == "" || day >= from) && (to == "" || day <= to) {
			kept = append(kept, s)
		}
	}
	body := map[string]any{"slots": kept, "hosts": res.Hosts}
	if res.Degraded {
		body["degraded"] = true
	}
	w.Header().Set("Cache-Control", "no-store")
	h.writeJSON(w, http.StatusOK, body)
}

// LinkSlots: GET /i/{token}/t/{slug}/slots.
func (h *Handler) LinkSlots(w http.ResponseWriter, r *http.Request) {
	g := h.linkFromRequest(w, r)
	if g == nil {
		return
	}
	if n, _ := h.linkStanding(r.Context(), g); n != linkOK {
		h.writeJSON(w, http.StatusOK, map[string]any{"slots": []slotJSON{}, "hosts": map[string]any{}})
		return
	}
	t := h.linkTypeFor(r.Context(), g.link, r.PathValue("slug"))
	if t == nil {
		h.writeError(w, http.StatusNotFound, "event type not found")
		return
	}
	h.writeLinkSlots(w, r, g.link, t.Slug)
}

// LinkBook books a time through the link: POST /i/{token}/book. The body is the booking
// page's own, so the page posts here exactly what it posts to /v1/bookings.
func (h *Handler) LinkBook(w http.ResponseWriter, r *http.Request) {
	g := h.linkFromRequest(w, r)
	if g == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var req struct {
		EventTypeSlug string           `json:"event_type_slug"`
		StartAt       string           `json:"start_at"`
		Name          string           `json:"name"`
		Email         string           `json:"email"`
		Timezone      string           `json:"timezone"`
		Language      string           `json:"language"`
		Honeypot      string           `json:"hp_extra"`
		Answers       []booking.Answer `json:"answers"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if strings.TrimSpace(req.Honeypot) != "" {
		h.writeError(w, http.StatusBadRequest, "invalid submission")
		return
	}
	loc := i18n.Resolve("", req.Language)
	req.Name = strings.TrimSpace(req.Name)
	if req.EventTypeSlug == "" || req.StartAt == "" || req.Name == "" || req.Email == "" {
		h.writeError(w, http.StatusBadRequest, "event_type_slug, start_at, name, and email are required")
		return
	}
	email, err := normalizeBookerEmail(req.Email)
	if err != nil {
		h.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	startAt, err := time.Parse(time.RFC3339, req.StartAt)
	if err != nil {
		h.writeError(w, http.StatusBadRequest, "start_at must be RFC3339 (e.g. 2026-06-15T09:00:00Z)")
		return
	}
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}
	if n, _ := h.linkStanding(r.Context(), g); n != linkOK {
		// 422, not 409: the page reads 409 as "that time was just taken" and offers others.
		msg := fmt.Sprintf(loc.T("personal_link_ask_owner"), g.owner)
		if n == linkBooked {
			msg = loc.T("personal_link_booked_title") + ". " + loc.T("personal_link_booked_text")
		}
		h.writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	l := g.link
	t := h.linkTypeFor(r.Context(), l, req.EventTypeSlug)
	if t == nil {
		h.writeError(w, http.StatusNotFound, "event type not found")
		return
	}
	answers, err := h.validateAnswersCore(r.Context(), t.ID, req.Answers, loc)
	if err != nil {
		h.writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	b, err := h.bookLinkType(r.Context(), l, t.Slug, t.Minutes, startAt,
		booking.Attendee{Name: req.Name, Email: email, IANATimezone: req.Timezone, Locale: loc.Code},
		answers, false, false)
	switch {
	case errors.Is(err, personallink.ErrNotBookable):
		h.writeError(w, http.StatusUnprocessableEntity, loc.T("personal_link_booked_title")+". "+loc.T("personal_link_booked_text"))
		return
	case errors.Is(err, errOutsidePersonalLinkWindows), errors.Is(err, errSlotUnavailable), errors.Is(err, booking.ErrDoubleBooked):
		h.writeError(w, http.StatusConflict, "this slot is no longer available; please select another time")
		return
	case errors.Is(err, errCalendarUnavailable):
		h.writeError(w, http.StatusServiceUnavailable, errCalendarUnavailable.Error())
		return
	case err != nil:
		h.logger.ErrorContext(r.Context(), "personal link: book", "error", err, "link", l.ID)
		h.writeError(w, http.StatusInternalServerError, "could not complete the booking")
		return
	}
	// What the guest typed is what the owner sees on the link from now on.
	if err := h.personalLinks().SaveGuestDetails(r.Context(), l.ID, email, l.GuestPhone); err != nil {
		h.logger.WarnContext(r.Context(), "personal link: save guest details", "error", err)
	}
	bj := toBookingJSON(b)
	for _, hd := range h.displayHostsForBooking(r.Context(), b.ID) {
		bj.Hosts = append(bj.Hosts, hostBrief{ID: hd.ID, Name: hd.Name, AvatarURL: hd.AvatarURL})
	}
	h.writeJSON(w, http.StatusCreated, bj)
	go h.tellOwnerLinkBooked(l.ID, b.ID, t.Name, req.Name, email) // #nosec G118 -- its own context: the request's ends as this handler returns
}

// tellOwnerLinkBooked sends the owner the Telegram note that a guest booked through their
// link, and leaves a line for their assistant. No Telegram, no note: the booking stands
// and its confirmation email goes out as for any booking.
func (h *Handler) tellOwnerLinkBooked(linkID, bookingID, typeName, guestName, guestEmail string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	l, err := h.personalLinks().ByID(ctx, linkID)
	if err != nil {
		return
	}
	b, err := h.bookingSvc.Get(ctx, bookingID)
	if err != nil {
		return
	}
	bot, _ := h.getTelegram()
	chatID, linked := h.telegramChatOf(ctx, l.UserID)
	if bot == nil || !linked || !h.assistantEnabled(ctx) {
		return
	}
	s, err := h.newOwnerSession(ctx, bot, l.UserID, chatID)
	if err != nil {
		return
	}
	start, end := b.StartAt.In(s.prof.Loc), b.EndAt.In(s.prof.Loc)
	when := start.Format("Mon 2 Jan") + ", " + start.Format("3:04 PM") + " to " + end.Format("3:04 PM") + " " + start.Format("MST")
	// The owner's own name for the guest leads; what the guest typed is shown beside it,
	// clipped, only when it differs. (Review note 17.5.)
	who := l.GuestName
	if typed := clipTyped(guestName, 80); typed != "" && !strings.EqualFold(typed, strings.TrimSpace(who)) {
		who += " (typed their name as \"" + typed + "\")"
	}
	text := fmt.Sprintf("Booked: %s\n%s\nWhen: %s\nEmail: %s", who, typeName, when, clipTyped(guestEmail, 254))
	if l.Topic != "" {
		text += "\nTopic: " + l.Topic
	}
	if l.PlaceAddress != "" {
		text += "\nWhere: " + l.PlaceAddress
	}
	if _, err := bot.Send(ctx, chatID, text, nil); err != nil {
		h.logger.WarnContext(ctx, "personal link: tell owner it was booked", "error", err)
	}
	// The assistant's history is replayed to the model as the owner's side of the chat, so it
	// carries the owner's name for the guest and never a word the guest typed.
	s.remember(ctx, "event", fmt.Sprintf("%s booked through their link: %s, %s.", l.GuestName, typeName, when))
}

// clipTyped is text a guest typed, made safe to show the owner in one line: no line breaks
// or control characters, and at most max characters.
func clipTyped(s string, max int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max])) + "…"
	}
	return s
}

// ---- the booking's own address: the link plus its key ----

// linkBookingFromRequest checks the link and key in the URL belong together and returns
// the booking. Anything else is the manage page's "link expired or invalid", which does
// not say which half was wrong.
func (h *Handler) linkBookingFromRequest(w http.ResponseWriter, r *http.Request, page bool) (*linkGuest, *booking.Booking) {
	refuse := func() (*linkGuest, *booking.Booking) {
		if page {
			h.renderManage(w, r, managePageData{TokenInvalid: true}, h.resolveLocale(r))
		} else {
			h.writeError(w, http.StatusNotFound, "manage link not found or expired")
		}
		return nil, nil
	}
	l, err := h.personalLinks().ByToken(r.Context(), r.PathValue("token"))
	if err != nil {
		return refuse()
	}
	b, err := h.bookingSvc.ValidateManageToken(r.Context(), r.PathValue("key"))
	if err != nil {
		return refuse()
	}
	if subtle.ConstantTimeCompare([]byte(l.BookingID), []byte(b.ID)) != 1 || l.BookingID == "" {
		return refuse()
	}
	g := &linkGuest{link: l, token: r.PathValue("token")}
	_ = h.db.QueryRowContext(r.Context(), `SELECT name FROM users WHERE id = ?`, l.UserID).Scan(&g.owner)
	return g, b
}

// LinkManagePage: GET /i/{token}/k/{key}.
func (h *Handler) LinkManagePage(w http.ResponseWriter, r *http.Request) {
	g, b := h.linkBookingFromRequest(w, r, true)
	if g == nil {
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	h.renderManageFor(w, r, r.PathValue("key"), b, g)
}

// LinkManageSlots: GET /i/{token}/k/{key}/slots, the times the booking can move to.
func (h *Handler) LinkManageSlots(w http.ResponseWriter, r *http.Request) {
	g, b := h.linkBookingFromRequest(w, r, false)
	if g == nil {
		return
	}
	var slug string
	if err := h.db.QueryRowContext(r.Context(), `SELECT slug FROM event_types WHERE id = ?`, b.EventTypeID).Scan(&slug); err != nil {
		h.writeError(w, http.StatusNotFound, "event type not found")
		return
	}
	h.writeLinkSlots(w, r, g.link, slug)
}

// linkOfBooking returns the personal link a booking was made through, or nil.
func (h *Handler) linkOfBooking(ctx context.Context, bookingID string) *personallink.Link {
	l, err := h.personalLinks().ByBooking(ctx, bookingID)
	if err != nil {
		return nil
	}
	return l
}

// linkAllowsMove reports whether a booking made through a link may move to newStart: the
// time must be one the link still offers for the booking's own meeting type. The owner's
// rules, their calendar and the link's windows are all inside that one question.
func (h *Handler) linkAllowsMove(ctx context.Context, l *personallink.Link, b *booking.Booking, newStart time.Time) (bool, error) {
	var slug string
	if err := h.db.QueryRowContext(ctx, `SELECT slug FROM event_types WHERE id = ?`, b.EventTypeID).Scan(&slug); err != nil {
		return false, nil
	}
	res, err := h.linkSlotsFor(ctx, l, slug, "UTC")
	if errors.Is(err, errEventTypeNotFound) {
		return false, nil // the meeting type was switched off: nothing left to move to
	}
	if err != nil {
		return false, err
	}
	for _, s := range res.Slots {
		if t, err := time.Parse(time.RFC3339, s.Start); err == nil && t.Equal(newStart) {
			return true, nil
		}
	}
	return false, nil
}

// manageURLFor is the address a guest manages a booking at: the personal link plus the
// key when it was made through one, the manage page otherwise.
//
// linkID names the link when the caller already knows it (the booking is being made through
// it right now, before the link points back at the booking); empty looks it up.
func (h *Handler) manageURLFor(ctx context.Context, bookingID, linkID, manageToken string) string {
	base := strings.TrimRight(h.publicURL(), "/")
	var l *personallink.Link
	if linkID != "" {
		l, _ = h.personalLinks().ByID(ctx, linkID)
	} else {
		l = h.linkOfBooking(ctx, bookingID)
	}
	if l != nil {
		if token, err := h.personalLinks().Token(ctx, l.UserID, l.ID); err == nil {
			return base + "/i/" + url.PathEscape(token) + "/k/" + url.PathEscape(manageToken)
		}
	}
	return base + "/manage/" + manageToken
}
