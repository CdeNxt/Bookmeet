// Package connstore holds the pieces of the calendar_connections upsert logic that
// are genuinely identical across every provider (Google, Microsoft, CalDAV) — the
// "-1 means any" filter convention, and the destination-claiming business rule. Each
// provider's row shape and OAuth/credential handling stay separate: Google/Microsoft
// store two OAuth tokens, CalDAV stores a username/password; Microsoft additionally
// tracks account_kind. Forcing those into one generic type would obscure more than it
// shares, so this package deliberately stays small.
package connstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrLimit is returned when saving a new calendar account would take the organisation
// past its plan's limit. A reconnection of an account already there is never refused.
var ErrLimit = errors.New("calendar: plan limit reached")

type limitKey struct{}

// WithLimit carries the plan's limit on calendar accounts (all of an organisation's people
// together) to the save that would add one. 0 or less, or a context without it, is no
// limit: a token refresh is never limited. Every provider's save runs ResolveFlags, so
// this is the one gate for Google, Microsoft and CalDAV alike.
func WithLimit(ctx context.Context, max int) context.Context {
	return context.WithValue(ctx, limitKey{}, max)
}

func limitFrom(ctx context.Context) int {
	max, _ := ctx.Value(limitKey{}).(int)
	return max
}

// Execer is satisfied by both *sql.DB and *sql.Tx — ResolveFlags runs inside whichever
// transaction the caller already opened for its own upsert.
type Execer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// WhereClause builds the "AND check_conflicts = ? AND is_destination = ?" fragment
// (plus its args) for a calendar_connections query. -1 for either parameter means
// "any" — that filter is omitted. Every provider's connection-loading query
// (httpClient/loadConn) uses this exact convention when picking one destination or
// filtering to conflict-checked connections.
func WhereClause(checkConflicts, isDestination int) (fragment string, args []any) {
	if checkConflicts >= 0 {
		fragment += " AND check_conflicts = ?"
		args = append(args, checkConflicts)
	}
	if isDestination >= 0 {
		fragment += " AND is_destination = ?"
		args = append(args, isDestination)
	}
	return fragment, args
}

// ResolveFlags decides the check_conflicts/is_destination flags for a connection about
// to be (re-)saved, keyed by (userID, provider, accountEmail):
//   - If a row already exists for that account, its flags are PRESERVED (existing=true)
//     — a token refresh must never change whether an account is conflict-checked or the
//     destination.
//   - Otherwise it's a new connection, refused with ErrLimit when the plan's limit (see
//     WithLimit) is already reached: check_conflicts defaults to 1, and is_destination
//     is 1 only if the user has no destination connection yet — claimed here, inside the
//     caller's transaction, so two concurrent first-connects can't both claim it.
//
// tx must be the same transaction the caller uses for its subsequent DELETE+INSERT, so
// this read and that write are atomic together.
func ResolveFlags(ctx context.Context, tx Execer, userID, provider, accountEmail string) (checkConflicts, isDestination int, existing bool, err error) {
	checkConflicts = 1
	var ec, ed int
	switch err := tx.QueryRowContext(ctx,
		`SELECT check_conflicts, is_destination FROM calendar_connections
		 WHERE user_id = ? AND provider = ? AND account_email = ?`,
		userID, provider, accountEmail).Scan(&ec, &ed); err {
	case nil:
		return ec, ed, true, nil
	case sql.ErrNoRows:
		if max := limitFrom(ctx); max > 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM calendar_connections`).Scan(&n); err != nil {
				return 0, 0, false, fmt.Errorf("connstore: count: %w", err)
			}
			if n >= max {
				return 0, 0, false, ErrLimit
			}
		}
		var destCount int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM calendar_connections WHERE user_id = ? AND is_destination = 1`,
			userID).Scan(&destCount); err != nil {
			return 0, 0, false, fmt.Errorf("connstore: dest check: %w", err)
		}
		if destCount == 0 {
			isDestination = 1
		}
		return checkConflicts, isDestination, false, nil
	default:
		return 0, 0, false, fmt.Errorf("connstore: flag lookup: %w", err)
	}
}

// DestinationCalendarID returns the sub-calendar within one connected account that the
// user picked as the write target, from connection_calendars.
//
// Why this is separate from calendar_connections.is_destination: those are two different
// questions. The connections row answers "which connected ACCOUNT do bookings go to";
// this answers "which calendar INSIDE that account". A Google account exposes many
// calendars and only ever writes to the account row's calendar_id, which is "primary" -
// so without this, a user who picks their work calendar gets conflict checking against it
// (conflicts.go already honours the selection) while bookings still land in their personal
// primary. That mismatch is what discussion #10 reported.
//
// ok=false means the account has no explicit sub-calendar choice, and the caller must keep
// the account-level calendar_id. That is the upgrade path: every existing install has rows
// seeded from calendar_connections with is_destination copied across, so behaviour is
// unchanged until someone actively picks a different calendar.
func DestinationCalendarID(ctx context.Context, q Execer, userID, provider, accountEmail string) (calendarID string, ok bool, err error) {
	switch err := q.QueryRowContext(ctx,
		`SELECT calendar_id FROM connection_calendars
		 WHERE user_id = ? AND provider = ? AND account_email = ? AND is_destination = 1
		 LIMIT 1`,
		userID, provider, accountEmail).Scan(&calendarID); err {
	case nil:
		if calendarID == "" {
			return "", false, nil
		}
		return calendarID, true, nil
	case sql.ErrNoRows:
		return "", false, nil
	default:
		return "", false, fmt.Errorf("connstore: destination calendar: %w", err)
	}
}
