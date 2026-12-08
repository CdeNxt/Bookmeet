// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package booking

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ListFilter narrows a booking listing. The zero value lists every non-cancelled
// booking in the workspace, ordered soonest-first - what the admin "All bookings"
// view wants.
//
// Every field is applied in SQL rather than by the caller. The bookings table grows
// without bound and the pool is a single connection (ARCHITECTURE §17), so filtering
// after the fact means loading an entire workspace to display one page of it.
type ListFilter struct {
	// ViewerID restricts the listing to bookings this user hosts, either as the
	// primary host or as an assigned host in booking_hosts - so Group attendees see
	// meetings they are on, not only the ones they lead. Empty lists the whole
	// workspace: no signed-in person gets that, whatever their role (a person's bookings
	// are their own); only internal callers and the local stdio MCP operator leave it empty.
	ViewerID string

	EventTypeID string // event_types.id, not the slug
	HostID      string // a specific host, resolved the same way ViewerID is
	TeamID      string // any member of this team hosts the booking

	// Status matches exactly when set. When empty, cancelled bookings are excluded:
	// that is the default every existing caller depends on, and it is why passing an
	// explicit status is the only way to see cancelled bookings at all. Ignored when
	// Groups is set.
	Status string

	// Groups lists by where a booking stands (GroupUpcoming, GroupPast, GroupCancelled;
	// see GroupOf) instead of by Status and When, which it replaces. More than one may be
	// given. Needs Now set. The order is then what is coming first, soonest first, and
	// everything else after it, most recent first.
	Groups []string

	// Search keeps bookings whose guest (name or email) or meeting type (name) contains
	// this text, whatever the case.
	Search string

	From time.Time // start_at >= From
	To   time.Time // start_at <  To

	// When is "upcoming" or "past", keyed on end_at rather than start_at so a meeting
	// that has begun but not finished still counts as upcoming. Needs Now set.
	When string
	Now  time.Time

	// Order is "desc" for most-recent-first (what the Past view wants); anything else
	// sorts soonest-first.
	Order string

	Limit  int // 0 means unlimited - only the internal wrappers should use that
	Offset int
}

// Counts reports how many bookings match a filter on each side of "now", ignoring
// the filter's own When, Limit and Offset. The bookings page needs both numbers for
// its tab labels, and deriving them client-side is exactly what pagination removes.
type Counts struct {
	Upcoming int
	Past     int
}

// Total is every booking matching the filter, on both sides of now.
func (c Counts) Total() int { return c.Upcoming + c.Past }

// Where a booking stands, as the Bookings page's three chips. Every booking is in exactly
// one, whatever its status: GroupOf decides, and groupSQL says the same thing to SQLite.
const (
	GroupUpcoming  = "upcoming"
	GroupPast      = "past"
	GroupCancelled = "cancelled"
)

// Groups are the groups in the order the page shows them.
var Groups = []string{GroupUpcoming, GroupPast, GroupCancelled}

// GroupOf is the one rule for which group a booking is in. A cancelled booking is
// Cancelled, whenever it was for. Anything else, including a status this code does not
// know, is Upcoming until it has ended and Past after: keyed on the end, so a meeting
// under way is still upcoming. So no status can fall between the groups and vanish.
func GroupOf(status string, endAt, now time.Time) string {
	if status == "cancelled" {
		return GroupCancelled
	}
	if endAt.Before(now.UTC().Truncate(time.Second)) {
		return GroupPast
	}
	return GroupUpcoming
}

// groupSQL is GroupOf for one group, as a condition. It reports false for a group it does
// not know. The upcoming and past conditions each take the current time once.
func groupSQL(group string) (cond string, needsNow, ok bool) {
	switch group {
	case GroupCancelled:
		return "bookings.status = 'cancelled'", false, true
	case GroupPast:
		return "(bookings.status != 'cancelled' AND bookings.end_at < ?)", true, true
	case GroupUpcoming:
		return "(bookings.status != 'cancelled' AND bookings.end_at >= ?)", true, true
	}
	return "", false, false
}

// searchesBooking matches bookings whose booker or meeting type contains a pattern. Takes
// the LIKE pattern three times.
const searchesBooking = `(EXISTS (
		SELECT 1 FROM booking_attendees sa
		WHERE sa.booking_id = bookings.id
		  AND (sa.name LIKE ? ESCAPE '\' OR sa.email LIKE ? ESCAPE '\'))
	OR EXISTS (
		SELECT 1 FROM event_types st
		WHERE st.id = bookings.event_type_id AND st.name LIKE ? ESCAPE '\'))`

// likePattern wraps text for a contains match, with LIKE's own wildcards made literal.
func likePattern(text string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(text) + "%"
}

// hostsBooking matches bookings a given user hosts. Takes the user id twice.
const hostsBooking = `(bookings.host_id = ? OR EXISTS (
		SELECT 1 FROM booking_hosts bh
		WHERE bh.booking_id = bookings.id AND bh.user_id = ?))`

// teamHostsBooking matches bookings hosted by any member of a team. Teams associate
// with bookings through people, not through the event type: event_types.team_id
// exists but nothing writes it, because a team is a shortcut for populating
// event_type_hosts rather than a stored relationship. A user in two teams therefore
// has their bookings counted under both, which is a known and accepted wrinkle.
const teamHostsBooking = `EXISTS (
		SELECT 1 FROM team_members tm
		WHERE tm.team_id = ?
		  AND (tm.user_id = bookings.host_id
		       OR EXISTS (SELECT 1 FROM booking_hosts bh
		                  WHERE bh.booking_id = bookings.id AND bh.user_id = tm.user_id)))`

// sqlTime renders t the way the bookings table stores start_at/end_at.
//
// Comparisons against these columns are lexicographic on an RFC3339 string, which is
// only order-preserving when both sides agree about fractional seconds - RFC3339Nano
// trims trailing zeros, and '.' sorts below 'Z'. Truncating to the second keeps the
// boundary free of a fractional part; booking times are slot-aligned so they have no
// fraction either, leaving at most a sub-second classification error at the exact
// boundary. The same convention is already relied on by hostBusy.
func sqlTime(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

// where builds the shared WHERE clause and its bound arguments. Every fragment is a
// compile-time literal and every value travels as a bound parameter, so the assembled
// string never contains caller input.
//
// includeWhen exists because Counts needs the same predicate set with the
// upcoming/past split removed.
func (f ListFilter) where(includeWhen bool) (string, []any) {
	var conds []string
	var args []any

	if len(f.Groups) > 0 {
		// Counted with the split removed (GroupCounts), every status is in.
		if includeWhen {
			var any []string
			for _, g := range f.Groups {
				cond, needsNow, ok := groupSQL(g)
				if !ok {
					continue
				}
				any = append(any, cond)
				if needsNow {
					args = append(args, sqlTime(f.Now))
				}
			}
			if len(any) == 0 {
				any = []string{"0"} // only unknown groups were asked for: nothing matches
			}
			conds = append(conds, "("+strings.Join(any, " OR ")+")")
		}
	} else if f.Status != "" {
		conds = append(conds, "bookings.status = ?")
		args = append(args, f.Status)
	} else {
		conds = append(conds, "bookings.status != 'cancelled'")
	}
	if f.ViewerID != "" {
		conds = append(conds, hostsBooking)
		args = append(args, f.ViewerID, f.ViewerID)
	}
	if f.HostID != "" {
		conds = append(conds, hostsBooking)
		args = append(args, f.HostID, f.HostID)
	}
	if f.TeamID != "" {
		conds = append(conds, teamHostsBooking)
		args = append(args, f.TeamID)
	}
	if f.EventTypeID != "" {
		conds = append(conds, "bookings.event_type_id = ?")
		args = append(args, f.EventTypeID)
	}
	if !f.From.IsZero() {
		conds = append(conds, "bookings.start_at >= ?")
		args = append(args, sqlTime(f.From))
	}
	if !f.To.IsZero() {
		conds = append(conds, "bookings.start_at < ?")
		args = append(args, sqlTime(f.To))
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		p := likePattern(q)
		conds = append(conds, searchesBooking)
		args = append(args, p, p, p)
	}
	if len(conds) == 0 {
		conds = append(conds, "1")
	}
	if includeWhen && len(f.Groups) == 0 && f.When != "" && !f.Now.IsZero() {
		switch f.When {
		case "past":
			conds = append(conds, "bookings.end_at < ?")
		default: // "upcoming"
			conds = append(conds, "bookings.end_at >= ?")
		}
		args = append(args, sqlTime(f.Now))
	}
	return "WHERE " + strings.Join(conds, "\n\t\t  AND "), args
}

// List returns the bookings matching f, ordered and paginated in SQL.
func (s *Service) List(ctx context.Context, f ListFilter) ([]Booking, error) {
	whereSQL, args := f.where(true)

	order := "ASC"
	if f.Order == "desc" {
		order = "DESC"
	}
	// start_at is not unique, so a second key keeps paging stable across requests -
	// without it two bookings at the same time can swap places between pages and one
	// of them is never shown.
	orderSQL := `start_at ` + order + `, id ` + order
	if len(f.Groups) > 0 {
		// What is coming first, soonest first; then what is over or cancelled, most
		// recent first. One list a person can read from the top.
		upcoming, _, _ := groupSQL(GroupUpcoming)
		orderSQL = `CASE WHEN ` + upcoming + ` THEN 0 ELSE 1 END,
			CASE WHEN ` + upcoming + ` THEN start_at END ASC, start_at DESC, id ASC`
		args = append(args, sqlTime(f.Now), sqlTime(f.Now))
	}
	q := `SELECT ` + bookingColumns + ` FROM bookings
		` + whereSQL + `
		ORDER BY ` + orderSQL //#nosec G202 -- whereSQL and orderSQL are assembled from literal fragments only; every value is bound via args

	if f.Limit > 0 {
		q += "\n\t\tLIMIT ? OFFSET ?"
		args = append(args, f.Limit, max(f.Offset, 0))
	}

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("booking: list: %w", err)
	}
	defer rows.Close()

	var out []Booking
	for rows.Next() {
		b, err := scanBooking(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// Counts returns how many bookings match f on each side of now. f's When, Limit and
// Offset are ignored, so one call labels both tabs.
//
// Conditional aggregation rather than two queries: the pool is a single connection,
// so a second round trip costs more than the CASE does.
func (s *Service) Counts(ctx context.Context, f ListFilter) (Counts, error) {
	whereSQL, args := f.where(false)
	now := f.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	q := `SELECT
		    COALESCE(SUM(CASE WHEN end_at >= ? THEN 1 ELSE 0 END), 0),
		    COALESCE(SUM(CASE WHEN end_at <  ? THEN 1 ELSE 0 END), 0)
		FROM bookings
		` + whereSQL //#nosec G202 -- whereSQL is assembled from literal fragments only; every value is bound via args

	nowStr := sqlTime(now)
	var c Counts
	err := s.db.QueryRowContext(ctx, q, append([]any{nowStr, nowStr}, args...)...).
		Scan(&c.Upcoming, &c.Past)
	if err != nil {
		return Counts{}, fmt.Errorf("booking: counts: %w", err)
	}
	return c, nil
}

// GroupCounts is how many bookings stand in each group, for the chips' numbers.
type GroupCounts struct {
	Upcoming  int
	Past      int
	Cancelled int
}

// GroupCounts counts the bookings matching f in each group, ignoring f's own Groups,
// Status, When, Limit and Offset: the search, the dates and whose bookings they are still
// apply, so a chip's number is what switching it on would show.
func (s *Service) GroupCounts(ctx context.Context, f ListFilter) (GroupCounts, error) {
	if len(f.Groups) == 0 {
		f.Groups = Groups
	}
	whereSQL, args := f.where(false)
	now := f.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	upcoming, _, _ := groupSQL(GroupUpcoming)
	past, _, _ := groupSQL(GroupPast)
	cancelled, _, _ := groupSQL(GroupCancelled)
	q := `SELECT
		    COALESCE(SUM(CASE WHEN ` + upcoming + ` THEN 1 ELSE 0 END), 0),
		    COALESCE(SUM(CASE WHEN ` + past + ` THEN 1 ELSE 0 END), 0),
		    COALESCE(SUM(CASE WHEN ` + cancelled + ` THEN 1 ELSE 0 END), 0)
		FROM bookings
		` + whereSQL //#nosec G202 -- every fragment is a literal; every value is bound via args

	nowStr := sqlTime(now)
	var c GroupCounts
	err := s.db.QueryRowContext(ctx, q, append([]any{nowStr, nowStr}, args...)...).
		Scan(&c.Upcoming, &c.Past, &c.Cancelled)
	if err != nil {
		return GroupCounts{}, fmt.Errorf("booking: group counts: %w", err)
	}
	return c, nil
}

// In is the count for one group.
func (c GroupCounts) In(group string) int {
	switch group {
	case GroupUpcoming:
		return c.Upcoming
	case GroupPast:
		return c.Past
	case GroupCancelled:
		return c.Cancelled
	}
	return 0
}
