package handler

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
)

// "Sign in as": the service operator opens the web admin as one of an organisation's
// users, to set things up or see what they see. docs/agent-notes/operator-console.md.
//
// The session is an ordinary row in that organisation's own sessions table, marked with
// who started it. Everything the operator then does is authorised as that user, by that
// organisation's handler, against that organisation's database alone. Only internal/orgs
// starts one, and only for the operator.

// SupportSessionLength is how long a "Sign in as" session lasts. It is never renewed.
const SupportSessionLength = 60 * time.Minute

// ErrNoSuchUser is returned when the chosen user is not an active member here.
var ErrNoSuchUser = errors.New("no such user in this organisation")

// SetOperator names the service operator's email. Only organisation 1 is given one.
func (h *Handler) SetOperator(email string) {
	h.operatorEmail = strings.ToLower(strings.TrimSpace(email))
}

// OperatorStatus says, for the start-up log, whether the console can be reached: "off" (no
// operator named), "ready" (the named address is the owner here) or "no owner has the
// operator address". It never returns the address.
func (h *Handler) OperatorStatus(ctx context.Context) string {
	if h.operatorEmail == "" {
		return "off"
	}
	var one int
	if h.db.QueryRowContext(ctx, `
		SELECT 1 FROM users WHERE is_owner = 1 AND archived_at IS NULL AND lower(email) = ?`,
		h.operatorEmail).Scan(&one) != nil {
		return "no owner has the operator address"
	}
	return "ready"
}

// isOperator reports whether a signed-in user of this organisation is the service operator:
// the configured address, the workspace owner, in a browser session of their own.
func (h *Handler) isOperator(u AuthUser) bool {
	return h.operatorEmail != "" && u.IsOwner && u.SupportBy == "" && !u.ViaAPIKey &&
		strings.EqualFold(u.Email, h.operatorEmail)
}

// Operator returns the operator's email when the request carries the operator's own browser
// session in this organisation. An API key, an MCP token or a "Sign in as" session never
// counts, so no agent and no borrowed session can reach the console.
func (h *Handler) Operator(r *http.Request) (string, bool) {
	if h.operatorEmail == "" || extractAPIKey(r) != "" {
		return "", false
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return "", false
	}
	return h.operatorSession(r.Context(), c.Value)
}

// OperatorSession is Operator for a session id held elsewhere (the one kept aside while
// the operator is signed in as someone).
func (h *Handler) OperatorSession(ctx context.Context, sessionID string) (string, bool) {
	if h.operatorEmail == "" || sessionID == "" {
		return "", false
	}
	return h.operatorSession(ctx, sessionID)
}

func (h *Handler) operatorSession(ctx context.Context, sessionID string) (string, bool) {
	var email string
	err := h.db.QueryRowContext(ctx, `
		SELECT u.email FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.expires_at > ? AND s.support_by = ''
		  AND u.archived_at IS NULL AND u.is_owner = 1`,
		sessionID, time.Now().UTC().Format(time.RFC3339)).Scan(&email)
	if err != nil || !strings.EqualFold(email, h.operatorEmail) {
		return "", false
	}
	return email, true
}

// SupportUser is one person the operator can sign in as.
type SupportUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Summary is what the console lists about an organisation.
type Summary struct {
	Users      []SupportUser `json:"users"`
	LastActive string        `json:"last_active"` // RFC 3339, or empty
}

// Summary lists this organisation's active users and when someone last signed in or booked.
func (h *Handler) Summary(ctx context.Context) (Summary, error) {
	var out Summary
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, name, email, CASE WHEN is_owner = 1 THEN 'owner' WHEN is_admin = 1 THEN 'admin' ELSE 'member' END
		FROM users WHERE archived_at IS NULL ORDER BY is_owner DESC, is_admin DESC, name`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var u SupportUser
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role); err != nil {
			return out, err
		}
		out.Users = append(out.Users, u)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	var last sql.NullString
	if err := h.db.QueryRowContext(ctx, `
		SELECT MAX(t) FROM (
			SELECT MAX(created_at) AS t FROM sessions WHERE support_by = ''
			UNION ALL SELECT MAX(created_at) FROM bookings)`).Scan(&last); err != nil {
		return out, err
	}
	out.LastActive = last.String
	return out, nil
}

// StartSupportSession makes a session as userID, marked as started by the operator. It
// lasts SupportSessionLength. organisation is the name the banner shows.
func (h *Handler) StartSupportSession(ctx context.Context, userID, operator, organisation string) (sessionID string, u SupportUser, expires time.Time, err error) {
	if operator == "" {
		return "", u, expires, errors.New("support session needs an operator")
	}
	err = h.db.QueryRowContext(ctx, `
		SELECT id, name, email, CASE WHEN is_owner = 1 THEN 'owner' WHEN is_admin = 1 THEN 'admin' ELSE 'member' END
		FROM users WHERE id = ? AND archived_at IS NULL`, userID).Scan(&u.ID, &u.Name, &u.Email, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", u, expires, ErrNoSuchUser
	}
	if err != nil {
		return "", u, expires, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", u, expires, err
	}
	sessionID = hex.EncodeToString(raw)
	expires = time.Now().UTC().Add(SupportSessionLength)
	if _, err := h.db.ExecContext(ctx,
		`INSERT INTO sessions (id, user_id, expires_at, support_by, support_org) VALUES (?, ?, ?, ?, ?)`,
		sessionID, u.ID, expires.Format(time.RFC3339), operator, organisation); err != nil {
		return "", u, expires, err
	}
	return sessionID, u, expires, nil
}

// EndSupportSession removes a "Sign in as" session. It reports false for a session that is
// not one (an ordinary session is never removed here).
func (h *Handler) EndSupportSession(ctx context.Context, sessionID string) bool {
	res, err := h.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ? AND support_by != ''`, sessionID)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// OnSupportEnd sets what is told when a "Sign in as" session is ended by signing out or by
// someone revoking the person's sessions, so the central log records the real end.
func (h *Handler) OnSupportEnd(f func(ctx context.Context, sessionID string)) { h.supportEnded = f }

// supportSessionsOf lists a person's "Sign in as" sessions.
func (h *Handler) supportSessionsOf(ctx context.Context, userID string) []string {
	rows, err := h.db.QueryContext(ctx, `SELECT id FROM sessions WHERE user_id = ? AND support_by != ''`, userID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// noteSupportEnded tells the log about each of these sessions that no longer exists.
func (h *Handler) noteSupportEnded(ctx context.Context, ids []string) {
	if h.supportEnded == nil {
		return
	}
	for _, id := range ids {
		if !h.IsSupportSession(ctx, id) {
			h.supportEnded(ctx, id)
		}
	}
}

// IsSupportSession reports whether the session id is a "Sign in as" session here.
func (h *Handler) IsSupportSession(ctx context.Context, sessionID string) bool {
	var one int
	return sessionID != "" && h.db.QueryRowContext(ctx,
		`SELECT 1 FROM sessions WHERE id = ? AND support_by != ''`, sessionID).Scan(&one) == nil
}

// OperatorsSettings refuses a route to everyone but the workspace owner, in the organisation
// that holds the service operator. It guards the settings an admin could use to become the
// operator or to take what BookMeet holds for every account: where mail is sent from (a
// sign-in link for the operator goes through it), scripts on public pages (they run in the
// operator's own browser session), and the stored keys for the AI model, Google, Zoom,
// LiveKit, storage and payments. An install with no operator keeps "an admin may change
// settings". It goes inside RequireAuth. (Review note 17.1.)
func (h *Handler) OperatorsSettings(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.operatorEmail != "" {
			if u, ok := userFromContext(r.Context()); !ok || !u.IsOwner {
				h.writeError(w, http.StatusForbidden, "only the workspace owner can change this")
				return
			}
		}
		next(w, r)
	}
}

// NotForSupport refuses a route to a "Sign in as" session. It guards everything that would
// outlive the session or reach beyond the web admin: API keys, AI-app connections, the
// Telegram link, passwords, ownership. The operator sees and fixes; they never leave
// themselves a way back in as that person.
func (h *Handler) NotForSupport(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u, ok := userFromContext(r.Context()); ok && u.SupportBy != "" {
			h.writeError(w, http.StatusForbidden, "not available while signed in as someone by BookMeet support")
			return
		}
		next(w, r)
	}
}
