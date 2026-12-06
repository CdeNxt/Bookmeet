package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/booking"
)

// The Bookings page shows a person's bookings by where they stand: upcoming, past or
// cancelled (booking.GroupOf is the one rule for which). Which of those a person wants to
// see is theirs, kept on their own user row, so it is the same on their phone and their
// laptop and nobody else's choice touches it. The same shape as the Personal links page's
// saved view (personal_link_view.go).

// defaultBookingsView is what someone who has never chosen sees: what is coming.
var defaultBookingsView = []string{booking.GroupUpcoming}

func knownBookingsGroup(g string) bool {
	for _, k := range booking.Groups {
		if g == k {
			return true
		}
	}
	return false
}

// bookingsViewOf reads a stored choice. Anything unknown in it is dropped, and a choice
// with nothing left is the usual view, so a bad row can never empty the page.
func bookingsViewOf(stored string) []string {
	return cleanBookingsView(strings.Split(stored, ","))
}

// cleanBookingsView keeps the known groups, once each, in the page's order.
func cleanBookingsView(chosen []string) []string {
	on := map[string]bool{}
	for _, g := range chosen {
		on[strings.TrimSpace(g)] = true
	}
	out := make([]string, 0, len(booking.Groups))
	for _, g := range booking.Groups {
		if on[g] {
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), defaultBookingsView...)
	}
	return out
}

// bookingsViewFor is the signed-in person's saved view.
func (h *Handler) bookingsViewFor(ctx context.Context, userID string) []string {
	var stored string
	if err := h.db.QueryRowContext(ctx, `SELECT bookings_view FROM users WHERE id = ?`, userID).Scan(&stored); err != nil {
		h.logger.WarnContext(ctx, "bookings: read saved view", "error", err)
	}
	return bookingsViewOf(stored)
}

// SetBookingsView handles PUT /v1/bookings/view: the signed-in person saves which groups
// of bookings they want to see. It changes their own row only.
func (h *Handler) SetBookingsView(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		h.writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	var req struct {
		View []string `json:"view"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if len(req.View) == 0 {
		h.writeError(w, http.StatusBadRequest, "choose at least one of upcoming, past, cancelled")
		return
	}
	for _, g := range req.View {
		if !knownBookingsGroup(g) {
			h.writeError(w, http.StatusBadRequest, "view can only hold upcoming, past and cancelled")
			return
		}
	}
	view := cleanBookingsView(req.View)
	if _, err := h.db.ExecContext(r.Context(), `UPDATE users SET bookings_view = ? WHERE id = ?`,
		strings.Join(view, ","), user.ID); err != nil {
		h.logger.ErrorContext(r.Context(), "bookings: save view", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"view": view})
}

// The Bookings page's date ranges. Days are the signed-in person's own (their time zone,
// their first day of the week), worked out here so the browser does no date arithmetic.
const (
	bookingsRangeThisWeek = "this_week"
	bookingsRangeNext7    = "next_7_days"
	bookingsRangeLast30   = "last_30_days"
	bookingsRangeCustom   = "custom"
)

// bookingsDateRange is the span of start times a range names: from the first moment of its
// first day up to, not including, the first moment of the day after its last.
//   - this_week: the person's week holding today, from their first day of the week.
//   - next_7_days: today and the six days after it.
//   - last_30_days: the thirty days ending today.
//   - custom: the days `from` and `to` (YYYY-MM-DD); either may be left out.
func bookingsDateRange(name, from, to string, user AuthUser, now time.Time) (time.Time, time.Time, error) {
	loc, err := time.LoadLocation(user.IANATZ)
	if err != nil || user.IANATZ == "" {
		loc = time.UTC
	}
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	var none time.Time
	switch name {
	case bookingsRangeThisWeek:
		back := (int(today.Weekday()) - user.WeekStart%7 + 7) % 7
		start := today.AddDate(0, 0, -back)
		return start, start.AddDate(0, 0, 7), nil
	case bookingsRangeNext7:
		return today, today.AddDate(0, 0, 7), nil
	case bookingsRangeLast30:
		return today.AddDate(0, 0, -29), today.AddDate(0, 0, 1), nil
	case bookingsRangeCustom:
		day := func(s, field string) (time.Time, error) {
			if s == "" {
				return none, nil
			}
			d, err := time.ParseInLocation("2006-01-02", s, loc)
			if err != nil {
				return none, fmt.Errorf("%s must be YYYY-MM-DD", field)
			}
			return d, nil
		}
		start, err := day(from, "from")
		if err != nil {
			return none, none, err
		}
		end, err := day(to, "to")
		if err != nil {
			return none, none, err
		}
		if !end.IsZero() {
			end = end.AddDate(0, 0, 1) // "to" names a day, and the whole of it is included
		}
		if !start.IsZero() && !end.IsZero() && !start.Before(end) {
			return none, none, fmt.Errorf("from must not be after to")
		}
		return start, end, nil
	}
	return none, none, fmt.Errorf("range must be one of this_week, next_7_days, last_30_days, custom")
}
