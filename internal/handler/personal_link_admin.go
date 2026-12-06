package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/personallink"
)

// The owner's personal links in the admin app: the same log the assistant reads on
// Telegram, to look through, copy a link from, or cancel one. It is read-only apart from
// cancelling. Making and changing a link stays with the assistant, which is where the
// offer is checked against the owner's availability before anything is created.

type personalLinkWindowJSON struct {
	Start string `json:"start"`
	End   string `json:"end"`
	// OutsideHours: some of this window is outside the owner's weekly hours and date
	// overrides for the link's meeting type, as those stand now.
	OutsideHours bool `json:"outside_hours,omitempty"`
}

// linkWindowsOutsideHours says, for each of a link's windows, whether any of it lies outside
// the owner's hours: the same rule the booking core applies to a time (withinHostHours), on
// the schedule as it is now. It reads the owner's rules only, never their calendar. A
// schedule that cannot be read marks nothing, so the list still loads.
func (h *Handler) linkWindowsOutsideHours(ctx context.Context, l *personallink.Link) []bool {
	out := make([]bool, len(l.Windows))
	hostLoc, rules, overrides, err := h.loadHostSchedule(ctx, l.UserID, l.EventTypeID)
	if err != nil {
		h.logger.WarnContext(ctx, "personal links: read hours", "error", err)
		return out
	}
	for i, w := range l.Windows {
		if inside, err := withinHostHours(hostLoc, rules, overrides, w.Start, w.End); err == nil {
			out[i] = !inside
		}
	}
	return out
}

// bookingOutsideHours says whether a booked meeting lies outside its owner's hours as they
// are now: the booking core's own rule (withinHostHours) asked about the meeting's start and
// end. It reads the owner's rules only, never their calendar. A schedule that cannot be read
// says nothing, so the list still loads and the page shows no tag it cannot stand behind.
func (h *Handler) bookingOutsideHours(ctx context.Context, userID, eventTypeID string, startAt, endAt time.Time) bool {
	hostLoc, rules, overrides, err := h.loadHostSchedule(ctx, userID, eventTypeID)
	if err != nil {
		h.logger.WarnContext(ctx, "personal links: read hours", "error", err)
		return false
	}
	inside, err := withinHostHours(hostLoc, rules, overrides, startAt, endAt)
	return err == nil && !inside
}

type personalLinkJSON struct {
	ID            string `json:"id"`
	GuestName     string `json:"guest_name"`
	GuestEmail    string `json:"guest_email"`
	GuestPhone    string `json:"guest_phone"`
	EventTypeName string `json:"event_type_name"`
	// DurationMinutes: how long the meeting is. The booked meeting's own length once there is
	// one, else the link's meeting type's. Left out when the guest may pick any meeting type.
	DurationMinutes int                      `json:"duration_minutes,omitempty"`
	Topic           string                   `json:"topic"`
	Place           string                   `json:"place"`
	Windows         []personalLinkWindowJSON `json:"windows"`
	Status          string                   `json:"status"`
	// Active: the guest can still use it, so it can be copied and cancelled.
	Active              bool `json:"active"`
	OutsideAvailability bool `json:"outside_availability"`
	// OutsideHours: at least one window is outside the owner's hours (see the windows).
	OutsideHours bool   `json:"outside_hours"`
	BookingID    string `json:"booking_id,omitempty"`
	BookedStart  string `json:"booked_start,omitempty"`
	// The booking made through the link, for the row and its Reschedule and Cancel: when
	// the meeting ends, when the guest booked it, who booked (the guest may have changed
	// the name the link was made for), and the meeting type the times are looked up by.
	BookedEnd           string `json:"booked_end,omitempty"`
	BookedAt            string `json:"booked_at,omitempty"`
	BookedByName        string `json:"booked_by_name,omitempty"`
	BookedByEmail       string `json:"booked_by_email,omitempty"`
	BookedEventTypeSlug string `json:"booked_event_type_slug,omitempty"`
	// BookedOutsideHours: the booked meeting itself is outside the owner's hours as they are
	// now (the booking core's own rule, withinHostHours, asked about the meeting's start and
	// end). The windows' OutsideHours says nothing about the meeting that was booked.
	BookedOutsideHours bool   `json:"booked_outside_hours,omitempty"`
	LastOpenedAt       string `json:"last_opened_at,omitempty"`
	ExpiresAt          string `json:"expires_at"`
	CreatedAt          string `json:"created_at"`
}

func rfc3339OrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// ListPersonalLinks handles GET /v1/personal-links: the signed-in owner's links, newest first.
func (h *Handler) ListPersonalLinks(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		h.writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	ctx := r.Context()
	links, err := h.personalLinks().List(ctx, user.ID)
	if err != nil {
		h.logger.ErrorContext(ctx, "personal links: list", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	names := map[string]string{}
	lengths := map[string]int{}
	if rows, err := h.db.QueryContext(ctx, `SELECT id, name, duration_minutes FROM event_types WHERE user_id = ?`, user.ID); err == nil {
		for rows.Next() {
			var id, name string
			var minutes int
			if rows.Scan(&id, &name, &minutes) == nil {
				names[id] = name
				lengths[id] = minutes
			}
		}
		rows.Close() // #nosec G104 -- rows already fully consumed above; nothing actionable on close error
	}
	out := make([]personalLinkJSON, 0, len(links))
	for _, l := range links {
		// A link whose booking was cancelled is given back first, so the row never says
		// "booked" for a meeting that is off.
		l = h.linkAfterCancel(ctx, l)
		item := personalLinkJSON{
			ID: l.ID, GuestName: l.GuestName, GuestEmail: l.GuestEmail, GuestPhone: l.GuestPhone,
			EventTypeName: linkMeetingName(l, names[l.EventTypeID]), Topic: l.Topic, Place: l.PlaceAddress,
			Status: l.Status, Active: l.Active(), OutsideAvailability: l.OutsideAvailability,
			BookingID: l.BookingID, LastOpenedAt: rfc3339OrEmpty(l.LastOpenedAt),
			ExpiresAt: rfc3339OrEmpty(l.ExpiresAt), CreatedAt: rfc3339OrEmpty(l.CreatedAt),
			Windows: make([]personalLinkWindowJSON, 0, len(l.Windows)),
		}
		if !l.AllTypes {
			item.DurationMinutes = lengths[l.EventTypeID]
		}
		// A claim is a booking in flight; to the owner that is "booked" a moment early.
		if l.Status == personallink.StatusClaiming {
			item.Status = personallink.StatusBooked
		}
		outside := h.linkWindowsOutsideHours(ctx, l)
		for i, win := range l.Windows {
			item.Windows = append(item.Windows, personalLinkWindowJSON{Start: rfc3339OrEmpty(win.Start), End: rfc3339OrEmpty(win.End), OutsideHours: outside[i]})
			item.OutsideHours = item.OutsideHours || outside[i]
		}
		if l.BookingID != "" {
			if b, err := h.bookingSvc.Get(ctx, l.BookingID); err == nil {
				item.BookedStart = rfc3339OrEmpty(b.StartAt)
				item.BookedEnd = rfc3339OrEmpty(b.EndAt)
				item.BookedAt = rfc3339OrEmpty(b.CreatedAt)
				if minutes := int(b.EndAt.Sub(b.StartAt) / time.Minute); minutes > 0 {
					item.DurationMinutes = minutes
				}
				item.BookedOutsideHours = h.bookingOutsideHours(ctx, l.UserID, b.EventTypeID, b.StartAt, b.EndAt)
				_ = h.db.QueryRowContext(ctx, `SELECT slug FROM event_types WHERE id = ?`, b.EventTypeID).Scan(&item.BookedEventTypeSlug)
				_ = h.db.QueryRowContext(ctx,
					`SELECT name, email FROM booking_attendees WHERE booking_id = ? ORDER BY is_organizer DESC LIMIT 1`, b.ID).
					Scan(&item.BookedByName, &item.BookedByEmail)
			}
		}
		out = append(out, item)
	}
	// view: which groups of links this person chose to see (see personal_link_view.go).
	h.writeJSON(w, http.StatusOK, map[string]any{"links": out, "view": h.linksViewFor(r, user.ID)})
}

// GetPersonalLinkURL handles GET /v1/personal-links/{id}/url: the address to send the guest
// again. It is fetched on its own, on a click, so a page of links is not a page of live
// tokens. Only a link that still works has one worth copying.
func (h *Handler) GetPersonalLinkURL(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		h.writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	links := h.personalLinks()
	l, err := links.Get(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		h.writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !l.Active() {
		h.writeError(w, http.StatusConflict, "this link no longer works")
		return
	}
	token, err := links.Token(r.Context(), user.ID, l.ID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "personal links: token", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.writeJSON(w, http.StatusOK, map[string]string{"url": strings.TrimRight(h.publicURL(), "/") + "/i/" + token})
}

// CancelPersonalLink handles DELETE /v1/personal-links/{id}. The link stops working; it
// stays in the list as cancelled. A link that was already used or closed is a conflict.
func (h *Handler) CancelPersonalLink(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		h.writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	err := h.personalLinks().Cancel(r.Context(), user.ID, r.PathValue("id"))
	switch {
	case errors.Is(err, personallink.ErrNotFound):
		h.writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, personallink.ErrNotBookable):
		h.writeError(w, http.StatusConflict, "this link was already used or closed")
	case err != nil:
		h.logger.ErrorContext(r.Context(), "personal links: cancel", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
