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

	"github.com/calnode/calnode/internal/featureflag"
)

// "Sign in as": the service operator opens the web admin as one of an organisation's
// users, to set things up or see what they see. docs/agent-notes/operator-console.md.
//
// The session is an ordinary row in that organisation's own sessions table, marked with
// who started it. Everything the operator then does is authorised as that user, by that
// organisation's handler, against that organisation's database alone. Only internal/orgs
// starts one, and only from the console's own listener.

// SupportSessionLength is how long a "Sign in as" session lasts. It is never renewed.
const SupportSessionLength = 60 * time.Minute

// ErrNoSuchUser is returned when the chosen user is not an active member here.
var ErrNoSuchUser = errors.New("no such user in this organisation")

// SetOperator names the service operator's email. Only organisation 1 is given one.
func (h *Handler) SetOperator(email string) {
	h.operatorEmail = strings.ToLower(strings.TrimSpace(email))
}

// OperatorStatus says, for the start-up log, whether an operator is named and is the owner
// here: "off" (no operator named), "ready" or "no owner has the operator address". It never
// returns the address. The operator reaches the console over Tailscale, never through a
// session in this organisation; naming them here only keeps the settings in
// OperatorsSettings to the owner.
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

// ── what the console asks one organisation about its people ─────────────────
//
// The console never opens this database. It asks here, and gets only what is chosen below:
// who the people are, which kinds of thing each has connected (never an account address, a
// token, a calendar's contents, a booking or a guest), and their feature switches.

// SupportFeature is one feature for one person: what is in force, and their own switch
// ("on", "off", or "" when they follow the account).
type SupportFeature struct {
	Key featureflag.Key   `json:"key"`
	On  bool              `json:"on"`
	Own featureflag.State `json:"own"`
}

// SupportMember is one person as the console's customer page shows them.
type SupportMember struct {
	SupportUser
	// Connected names the kinds of calendar and app the person has connected, and nothing
	// about them: "Google Calendar", "Zoom", "Telegram", "An AI app".
	Connected []string         `json:"connected"`
	Features  []SupportFeature `json:"features"`
	// PasswordSignIn is false for someone who signs in without a password (Google or
	// Microsoft only): a reset email would be of no use to them.
	PasswordSignIn bool `json:"password_sign_in"`
}

var calendarKinds = map[string]string{
	"google":    "Google Calendar",
	"microsoft": "Microsoft calendar",
	"caldav":    "CalDAV calendar",
}

// SupportMembers lists this organisation's active people for the console's customer page.
func (h *Handler) SupportMembers(ctx context.Context) ([]SupportMember, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, name, email, CASE WHEN is_owner = 1 THEN 'owner' WHEN is_admin = 1 THEN 'admin' ELSE 'member' END, email_login
		FROM users WHERE archived_at IS NULL ORDER BY is_owner DESC, is_admin DESC, name`)
	if err != nil {
		return nil, err
	}
	var out []SupportMember
	for rows.Next() {
		m := SupportMember{Connected: []string{}}
		var emailLogin int
		if err := rows.Scan(&m.ID, &m.Name, &m.Email, &m.Role, &emailLogin); err != nil {
			_ = rows.Close()
			return nil, err
		}
		m.PasswordSignIn = emailLogin != 0
		out = append(out, m)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sw, err := h.flags.Current(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Connected, err = h.connectedKinds(ctx, out[i].ID); err != nil {
			return nil, err
		}
		for _, d := range featureflag.All() {
			f := SupportFeature{Key: d.Key, On: h.featureOn(ctx, out[i].ID, d.Key)}
			if st, set := sw.People[d.Key][out[i].ID]; set {
				f.Own = st
			}
			out[i].Features = append(out[i].Features, f)
		}
	}
	return out, nil
}

// connectedKinds names what one person has connected, by kind alone. Each query selects a
// kind or a count and nothing else, so nothing more can be handed on by mistake.
func (h *Handler) connectedKinds(ctx context.Context, userID string) ([]string, error) {
	out := []string{}
	rows, err := h.db.QueryContext(ctx,
		`SELECT DISTINCT provider FROM calendar_connections WHERE user_id = ? ORDER BY provider`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var provider string
		if err := rows.Scan(&provider); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if name, ok := calendarKinds[provider]; ok {
			out = append(out, name)
		} else {
			out = append(out, "A calendar")
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, k := range []struct{ name, query string }{
		{"Zoom", `SELECT COUNT(*) FROM zoom_connections WHERE user_id = ?`},
		{"Gmail, to send from", `SELECT COUNT(*) FROM gmail_senders WHERE user_id = ?`},
		{"Telegram", `SELECT COUNT(*) FROM telegram_links WHERE user_id = ?`},
		{"An AI app", `SELECT COUNT(DISTINCT client_id) FROM oauth_access_tokens WHERE user_id = ?`},
	} {
		var n int
		if err := h.db.QueryRowContext(ctx, k.query, userID).Scan(&n); err != nil {
			return nil, err
		}
		switch {
		case n == 1 || (n > 1 && k.name != "An AI app"):
			out = append(out, k.name)
		case n > 1:
			out = append(out, "AI apps")
		}
	}
	return out, nil
}

// activeMember finds one active person here.
func (h *Handler) activeMember(ctx context.Context, userID string) (u SupportUser, emailLogin bool, err error) {
	var login int
	err = h.db.QueryRowContext(ctx, `
		SELECT id, name, email, CASE WHEN is_owner = 1 THEN 'owner' WHEN is_admin = 1 THEN 'admin' ELSE 'member' END, email_login
		FROM users WHERE id = ? AND archived_at IS NULL`, userID).Scan(&u.ID, &u.Name, &u.Email, &u.Role, &login)
	if errors.Is(err, sql.ErrNoRows) {
		return u, false, ErrNoSuchUser
	}
	return u, login != 0, err
}

// SetPersonFlag sets one person's own switch for one feature, from the console: "on",
// "off", or "" to follow the account again. It is the same switch the Feature flags page
// writes (featureflag.Store), for this person in this organisation alone. by is who did it.
func (h *Handler) SetPersonFlag(ctx context.Context, userID string, k featureflag.Key, st featureflag.State, by string) (SupportUser, error) {
	u, _, err := h.activeMember(ctx, userID)
	if err != nil {
		return u, err
	}
	if st == featureflag.ForcedOff {
		return u, featureflag.ErrInvalid
	}
	return u, h.flags.Set(ctx, k, u.ID, st, by)
}

// ErrNoMail is returned when this organisation has no way to send email.
var ErrNoMail = errors.New("this organisation cannot send email")

// ErrNoPasswordSignIn is returned for a person who does not sign in with a password.
var ErrNoPasswordSignIn = errors.New("this person does not sign in with a password")

// SendPasswordResetTo emails one person the ordinary password-reset link: the same token,
// email and hour as "Forgot password" on the sign-in page (sendPasswordReset). It returns
// who it went to and whether it was sent. The token and the link are never returned.
func (h *Handler) SendPasswordResetTo(ctx context.Context, userID string) (SupportUser, error) {
	u, emailLogin, err := h.activeMember(ctx, userID)
	if err != nil {
		return u, err
	}
	if !emailLogin {
		return u, ErrNoPasswordSignIn
	}
	if h.mailer == nil || h.MailSource() == "none" {
		return u, ErrNoMail
	}
	return u, h.sendPasswordReset(ctx, u.ID, u.Email)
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

// EndSupportSessionWhere removes the "Sign in as" sessions that match, and reports how
// many. It is for ending one known only by a hash of its id (a hand-off nobody opened).
// An ordinary session is never offered to match and never removed here.
func (h *Handler) EndSupportSessionWhere(ctx context.Context, match func(sessionID string) bool) int {
	rows, err := h.db.QueryContext(ctx, `SELECT id FROM sessions WHERE support_by != ''`)
	if err != nil {
		return 0
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil && match(id) {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	n := 0
	for _, id := range ids {
		if h.EndSupportSession(ctx, id) {
			n++
		}
	}
	return n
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
