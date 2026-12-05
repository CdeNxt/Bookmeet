package orgs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/handler"
)

// The operator's console: the one place that looks across organisations.
//
// The operator is one person, named in the server's configuration
// (BOOKMEET_OPERATOR_EMAIL), and must be signed in to organisation 1 as its owner in a
// browser session of their own. Nothing else reaches these routes: not another
// organisation's owner, not an API key or AI-app token, not a "Sign in as" session.
// Everyone else gets the same 404 a missing page gives.
//
// The console reads each organisation only through what its handler chooses to answer
// (handler.Summary) and never opens a database itself.
// docs/agent-notes/operator-console.md.

const consoleSchema = `
CREATE TABLE IF NOT EXISTS support_log (
    id           INTEGER PRIMARY KEY,
    operator     TEXT NOT NULL,           -- the operator's email
    org_id       INTEGER NOT NULL,
    org_name     TEXT NOT NULL,
    user_id      TEXT NOT NULL,
    user_email   TEXT NOT NULL,
    session_hash TEXT NOT NULL,           -- SHA-256 of the session id, never the id
    started_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    ended_at     TEXT NOT NULL DEFAULT '' -- empty until Return; past expires_at it ran out
);`

// operatorCookie keeps the operator's own session aside while they are signed in as
// someone, so "Return to my account" can put it back.
const operatorCookie = "bookmeet_operator"

func operatorFromEnv() string {
	return strings.ToLower(strings.TrimSpace(os.Getenv("BOOKMEET_OPERATOR_EMAIL")))
}

// consoleRoutes adds the console to the router. They are the manager's own routes, served
// before any organisation is chosen.
func (m *Manager) consoleRoutes(mux *http.ServeMux) {
	operator := func(next func(w http.ResponseWriter, r *http.Request, operator string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			first := m.get(DefaultOrg)
			if first == nil {
				http.NotFound(w, r)
				return
			}
			email, ok := first.handler.Operator(r)
			if !ok {
				http.NotFound(w, r)
				return
			}
			next(w, r, email)
		}
	}
	mux.HandleFunc("GET /v1/console/organisations", operator(m.consoleOrganisations))
	mux.HandleFunc("GET /v1/console/support/log", operator(m.consoleSupportLog))
	mux.HandleFunc("POST /v1/console/support", operator(m.consoleSignInAs))
	mux.HandleFunc("GET /v1/console/flags", operator(m.consoleFlags))
	mux.HandleFunc("PUT /v1/console/flags", operator(m.consoleSetFlag))
	mux.HandleFunc("GET /v1/console/invitations", operator(m.consoleInvitations))
	mux.HandleFunc("POST /v1/console/invitations", operator(m.consoleInvite))
	mux.HandleFunc("POST /v1/console/invitations/withdraw", operator(m.consoleWithdrawInvitation))
	// The page an invitation link opens. The link is the credential: whoever holds an
	// unused one may create the account it was made for (invitations.go).
	mux.HandleFunc("GET /join/{token}", m.joinForm)
	mux.HandleFunc("POST /join/{token}", m.joinCreate)
	// Return is for whoever holds a "Sign in as" session: by then the browser's session
	// is the other person's, so the operator check cannot be made on it.
	mux.HandleFunc("POST /v1/console/support/end", m.consoleReturn)
}

func consoleJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func consoleError(w http.ResponseWriter, status int, msg string) {
	consoleJSON(w, status, map[string]string{"error": msg})
}

type consoleOrganisation struct {
	ID         int64                 `json:"id"`
	Name       string                `json:"name"`
	CreatedAt  string                `json:"created_at"`
	Available  bool                  `json:"available"` // loaded and serving
	Owner      *handler.SupportUser  `json:"owner"`
	Members    int                   `json:"members"`
	Users      []handler.SupportUser `json:"users"`
	LastActive string                `json:"last_active"`
	Mail       string                `json:"mail"` // "own", "bookmeet" or "none": where its email goes from
}

func (m *Manager) consoleOrganisations(w http.ResponseWriter, r *http.Request, _ string) {
	rows, err := m.central.QueryContext(r.Context(), `SELECT id, name, created_at FROM organisations ORDER BY id`)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not list organisations")
		return
	}
	var out []consoleOrganisation
	for rows.Next() {
		var o consoleOrganisation
		if err := rows.Scan(&o.ID, &o.Name, &o.CreatedAt); err != nil {
			_ = rows.Close()
			consoleError(w, http.StatusInternalServerError, "could not list organisations")
			return
		}
		out = append(out, o)
	}
	_ = rows.Close()
	for i := range out {
		loaded := m.get(out[i].ID)
		if loaded == nil {
			continue
		}
		s, err := loaded.handler.Summary(r.Context())
		if err != nil {
			m.logger.ErrorContext(r.Context(), "console: summary", "organisation", out[i].ID, "error", err)
			continue
		}
		out[i].Available, out[i].Users, out[i].Members, out[i].LastActive = true, s.Users, len(s.Users), s.LastActive
		out[i].Mail = loaded.handler.MailSource()
		for j := range s.Users {
			if s.Users[j].Role == "owner" {
				out[i].Owner = &s.Users[j]
				break
			}
		}
	}
	sender := map[string]any{"set": false, "address": ""}
	if p := m.platformMail(); p != nil {
		sender = map[string]any{"set": true, "address": p.From}
	}
	consoleJSON(w, http.StatusOK, map[string]any{"organisations": out, "sender": sender})
}

func sessionHash(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- HttpOnly and SameSite are set; Secure follows BASE_URL (false only for local http), which gosec cannot see
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   !devMode(&m.cfg),
	})
}

// consoleSignInAs starts a "Sign in as" session: the operator's browser becomes that user's
// web admin for at most an hour. Start and end are written to the central log.
func (m *Manager) consoleSignInAs(w http.ResponseWriter, r *http.Request, operator string) {
	var req struct {
		Organisation int64  `json:"organisation"`
		UserID       string `json:"user_id"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil || json.Unmarshal(body, &req) != nil || req.Organisation == 0 || req.UserID == "" {
		consoleError(w, http.StatusBadRequest, "organisation and user_id are required")
		return
	}
	own, err := r.Cookie(handler.SessionCookieName)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	o := m.get(req.Organisation)
	if o == nil {
		consoleError(w, http.StatusNotFound, "that organisation is not available")
		return
	}
	var name string
	if err := m.central.QueryRowContext(r.Context(), `SELECT name FROM organisations WHERE id = ?`, o.id).Scan(&name); err != nil {
		consoleError(w, http.StatusNotFound, "that organisation is not available")
		return
	}
	id, user, expires, err := o.handler.StartSupportSession(r.Context(), req.UserID, operator, name)
	if errors.Is(err, handler.ErrNoSuchUser) {
		consoleError(w, http.StatusNotFound, "that user is not in the organisation")
		return
	}
	if err != nil {
		m.logger.ErrorContext(r.Context(), "console: sign in as", "organisation", o.id, "error", err)
		consoleError(w, http.StatusInternalServerError, "could not sign in as that user")
		return
	}
	// No log line, no session: the record is part of the feature, not a nicety.
	if _, err := m.central.ExecContext(r.Context(), `
		INSERT INTO support_log (operator, org_id, org_name, user_id, user_email, session_hash, started_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		operator, o.id, name, user.ID, user.Email, sessionHash(id), now(), expires.Format(time.RFC3339)); err != nil {
		o.handler.EndSupportSession(r.Context(), id)
		m.logger.ErrorContext(r.Context(), "console: write support log", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not sign in as that user")
		return
	}
	m.logger.InfoContext(r.Context(), "console: signed in as a user", "operator", operator, "organisation", o.id, "user", user.ID)
	length := int(handler.SupportSessionLength.Seconds())
	m.setCookie(w, operatorCookie, own.Value, length+600)
	m.setCookie(w, handler.SessionCookieName, id, length)
	consoleJSON(w, http.StatusOK, map[string]any{"user": user, "organisation": name, "expires_at": expires.Format(time.RFC3339)})
}

// supportEnded writes the end of a "Sign in as" session that was not ended by Return: the
// operator signed out, or the person or an admin revoked the person's sessions.
func (m *Manager) supportEnded(ctx context.Context, sessionID string) {
	if _, err := m.central.ExecContext(ctx,
		`UPDATE support_log SET ended_at = ? WHERE session_hash = ? AND ended_at = ''`,
		now(), sessionHash(sessionID)); err != nil {
		m.logger.ErrorContext(ctx, "console: write support log", "error", err)
	}
}

// consoleReturn ends a "Sign in as" session and puts the operator's own session back.
func (m *Manager) consoleReturn(w http.ResponseWriter, r *http.Request) {
	ended := false
	if c, err := r.Cookie(handler.SessionCookieName); err == nil && c.Value != "" {
		for _, o := range m.loaded() {
			if o.handler.EndSupportSession(r.Context(), c.Value) {
				ended = true
				m.supportEnded(r.Context(), c.Value)
				break
			}
		}
	}
	kept, err := r.Cookie(operatorCookie)
	if !ended && err != nil {
		http.NotFound(w, r) // neither a "Sign in as" session nor an operator who started one
		return
	}
	restored := false
	if err == nil {
		if first := m.get(DefaultOrg); first != nil {
			if _, ok := first.handler.OperatorSession(r.Context(), kept.Value); ok {
				m.setCookie(w, handler.SessionCookieName, kept.Value, 30*24*3600)
				restored = true
			}
		}
	}
	if !restored && ended {
		m.setCookie(w, handler.SessionCookieName, "", -1)
	}
	m.setCookie(w, operatorCookie, "", -1)
	if !ended && !restored {
		http.NotFound(w, r) // a kept cookie that is not the operator's session
		return
	}
	consoleJSON(w, http.StatusOK, map[string]any{"ended": ended, "restored": restored})
}

func (m *Manager) consoleSupportLog(w http.ResponseWriter, r *http.Request, _ string) {
	rows, err := m.central.QueryContext(r.Context(), `
		SELECT operator, org_id, org_name, user_email, started_at, expires_at, ended_at
		FROM support_log ORDER BY id DESC LIMIT 200`)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the log")
		return
	}
	defer rows.Close()
	type entry struct {
		Operator     string `json:"operator"`
		Organisation int64  `json:"organisation"`
		Name         string `json:"organisation_name"`
		User         string `json:"user_email"`
		StartedAt    string `json:"started_at"`
		EndedAt      string `json:"ended_at"`
		How          string `json:"how"` // active | returned (ended early) | expired
	}
	out := []entry{}
	current := time.Now().UTC().Format(time.RFC3339)
	for rows.Next() {
		var e entry
		var expires string
		if err := rows.Scan(&e.Operator, &e.Organisation, &e.Name, &e.User, &e.StartedAt, &expires, &e.EndedAt); err != nil {
			consoleError(w, http.StatusInternalServerError, "could not read the log")
			return
		}
		switch {
		case e.EndedAt != "":
			e.How = "returned"
		case expires <= current:
			e.How, e.EndedAt = "expired", expires
		default:
			e.How = "active"
		}
		out = append(out, e)
	}
	consoleJSON(w, http.StatusOK, map[string]any{"log": out})
}
