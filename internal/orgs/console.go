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
	"strconv"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/featureflag"
	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/server"
)

// The operator's console: the one place that looks across organisations.
//
// It is served on its own listener, behind Tailscale or Cloudflare Access
// (console_tailnet.go), and nowhere else: nothing in the customer app is the console, and
// no session, API key or AI-app token of any organisation reaches it. Who is asking is the
// login the door finds on each request; what they may do is the staff list's to say
// (console_staff.go, console_permissions.go).
//
// The console reads each organisation only through what its handler chooses to answer
// (handler.Summary, handler.SupportMembers) and changes it only through what its handler
// offers (StartSupportSession, SetPersonFlag, SendPasswordResetTo). It never opens a
// database itself. docs/agent-notes/operator-console.md.

const consoleSchema = `
CREATE TABLE IF NOT EXISTS support_log (
    id           INTEGER PRIMARY KEY,
    operator     TEXT NOT NULL,           -- who started it: their Tailscale login
    org_id       INTEGER NOT NULL,
    org_name     TEXT NOT NULL,
    user_id      TEXT NOT NULL,
    user_email   TEXT NOT NULL,
    session_hash TEXT NOT NULL,           -- SHA-256 of the session id, never the id
    started_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    ended_at     TEXT NOT NULL DEFAULT '' -- empty until it is ended; past expires_at it ran out
);
-- One-time codes that carry a "Sign in as" session from the console to the customer app,
-- which is another origin (console_handoff.go). A row lives for a minute at most.
CREATE TABLE IF NOT EXISTS support_handoffs (
    code_hash    TEXT PRIMARY KEY,        -- SHA-256 of the code, never the code
    org_id       INTEGER NOT NULL,
    session_hash TEXT NOT NULL,           -- the session it opens, as in support_log
    sealed       TEXT NOT NULL,           -- the session id, encrypted with a key made from the code
    expires_at   TEXT NOT NULL
);
-- What was done from the console to one person or account, other than "Sign in as".
CREATE TABLE IF NOT EXISTS console_actions (
    id         INTEGER PRIMARY KEY,
    operator   TEXT NOT NULL,             -- their Tailscale login
    action     TEXT NOT NULL,             -- feature | account_feature | password_reset | invitation | invitation_withdrawn
    org_id     INTEGER NOT NULL,          -- 0: all accounts
    org_name   TEXT NOT NULL DEFAULT '',
    user_id    TEXT NOT NULL DEFAULT '',
    user_email TEXT NOT NULL DEFAULT '',
    detail     TEXT NOT NULL DEFAULT '',  -- never a password, a token or a link
    at         TEXT NOT NULL
);`

func operatorFromEnv() string {
	return strings.ToLower(strings.TrimSpace(os.Getenv("BOOKMEET_OPERATOR_EMAIL")))
}

// ownRoutes are the manager's own routes on the public listener: the ones that are served
// before any organisation is chosen, because what they are about lives in the central
// database. Each is public, and its credential is in the request itself. They are not in
// routeRules; their inventory is ownInventory in console_test.go, and a route added here
// without a line there fails the build. Nothing of the console is among them.
func (m *Manager) ownRoutes() *server.RouteMux {
	mux := &server.RouteMux{ServeMux: http.NewServeMux()}
	// The page an invitation link opens. The link is the credential: whoever holds an
	// unused one may create the account it was made for (invitations.go).
	mux.HandleFunc("GET /join/{token}", m.joinForm)
	mux.HandleFunc("POST /join/{token}", m.joinCreate)
	// Where the console's "Sign in as" lands in the customer app (console_handoff.go).
	mux.HandleFunc("GET "+handoffPath, m.handoffLimit(m.supportEnter))
	// The homepage's "Join the beta" form (beta.go). No credential: anyone may ask. A
	// hidden field, a minimum time to fill it in and a limit per address keep scripts out.
	mux.HandleFunc("POST /beta", m.betaLimit(m.betaSignup))
	return mux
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

// consoleAccount is one account as the console's list shows it.
type consoleAccount struct {
	ID         int64                `json:"id"`
	Name       string               `json:"name"`
	CreatedAt  string               `json:"created_at"`
	Available  bool                 `json:"available"` // loaded and serving
	Owner      *handler.SupportUser `json:"owner"`
	Members    int                  `json:"members"`
	LastActive string               `json:"last_active"`
	Mail       string               `json:"mail"` // "own", "bookmeet" or "none": where its email goes from
	// Matched names the people a search found in this account, when it was not found by
	// its own name alone.
	Matched []handler.SupportUser `json:"matched,omitempty"`
}

// account reads one organisation's line: the central row, and what its own handler
// answers. users is everyone in it, for the search.
func (m *Manager) account(ctx context.Context, a *consoleAccount) (users []handler.SupportUser) {
	loaded := m.get(a.ID)
	if loaded == nil {
		return nil
	}
	s, err := loaded.handler.Summary(ctx)
	if err != nil {
		m.logger.ErrorContext(ctx, "console: summary", "organisation", a.ID, "error", err)
		return nil
	}
	a.Available, a.Members, a.LastActive = true, len(s.Users), s.LastActive
	a.Mail = loaded.handler.MailSource()
	for j := range s.Users {
		if s.Users[j].Role == "owner" {
			a.Owner = &s.Users[j]
			break
		}
	}
	return s.Users
}

func (m *Manager) accounts(ctx context.Context) ([]consoleAccount, error) {
	rows, err := m.central.QueryContext(ctx, `SELECT id, name, created_at FROM organisations ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []consoleAccount
	for rows.Next() {
		var a consoleAccount
		if err := rows.Scan(&a.ID, &a.Name, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// redact narrows one account's line to what the viewer may read.
func (a *consoleAccount) redact(who consoleViewer) {
	a.Name = who.text(a.Name)
	if a.Owner != nil {
		owner := who.user(*a.Owner)
		a.Owner = &owner
	}
	for i := range a.Matched {
		a.Matched[i] = who.user(a.Matched[i])
	}
}

// consoleCustomers handles GET /v1/console/customers: every account, or with ?q= those
// whose name, or one of whose people's name or email address, contains the words. The
// search runs here, on the server, over what each organisation's handler answered, and
// over what the viewer may read: without contact details it does not match on addresses.
func (m *Manager) consoleCustomers(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	all, err := m.accounts(r.Context())
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not list accounts")
		return
	}
	q := strings.ToLower(strings.TrimSpace(clip(r.URL.Query().Get("q"), 200)))
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	out := []consoleAccount{}
	for i := range all {
		users := m.account(r.Context(), &all[i])
		found := q == ""
		if !found {
			for _, u := range users {
				if has(who.text(u.Name)) || has(who.address(u.Email)) {
					all[i].Matched = append(all[i].Matched, u)
				}
			}
			found = has(who.text(all[i].Name)) || len(all[i].Matched) > 0
		}
		if found {
			all[i].redact(who)
			out = append(out, all[i])
		}
	}
	sender := map[string]any{"set": false, "address": ""}
	if p := m.platformMail(); p != nil {
		sender = map[string]any{"set": true, "address": p.From}
	}
	consoleJSON(w, http.StatusOK, map[string]any{"customers": out, "total": len(all), "sender": sender})
}

// consoleCustomer is one account's page.
type consoleCustomer struct {
	consoleAccount
	People []handler.SupportMember `json:"people"`
	Flags  []featureflag.Def       `json:"flags"`
	// Account is what the whole account has, for an account on the shared service. It is
	// absent for the first organisation, whose "everyone" switches are on its own Feature
	// flags page.
	Account *consoleFlagAccount `json:"account,omitempty"`
	// Plan is the account's plan, its limits and what it uses; only for someone who may
	// see plans.
	Plan    *consolePlan      `json:"plan,omitempty"`
	Log     []supportLogEntry `json:"log"`
	Actions []consoleAction   `json:"actions"`
}

// customer finds the account a console route names in its path, loaded.
func (m *Manager) customer(w http.ResponseWriter, r *http.Request) (*organisation, consoleAccount, bool) {
	var a consoleAccount
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		consoleError(w, http.StatusNotFound, "no such account")
		return nil, a, false
	}
	if err := m.central.QueryRowContext(r.Context(),
		`SELECT id, name, created_at FROM organisations WHERE id = ?`, id).Scan(&a.ID, &a.Name, &a.CreatedAt); err != nil {
		consoleError(w, http.StatusNotFound, "no such account")
		return nil, a, false
	}
	o := m.get(id)
	if o == nil {
		consoleError(w, http.StatusServiceUnavailable, "that account is not available right now")
		return nil, a, false
	}
	return o, a, true
}

// consoleCustomerPage handles GET /v1/console/customers/{id}. Feature switches, the logs
// and contact details are on it only for someone who may see them.
func (m *Manager) consoleCustomerPage(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	o, a, ok := m.customer(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	out := consoleCustomer{consoleAccount: a, Flags: []featureflag.Def{}, Log: []supportLogEntry{}, Actions: []consoleAction{}}
	m.account(ctx, &out.consoleAccount)
	out.redact(who)
	people, err := o.handler.SupportMembers(ctx)
	if err != nil {
		m.logger.ErrorContext(ctx, "console: people", "organisation", o.id, "error", err)
		consoleError(w, http.StatusInternalServerError, "could not read that account")
		return
	}
	for i := range people {
		people[i].SupportUser = who.user(people[i].SupportUser)
		if !who.can(permFeaturesView) {
			people[i].Features = []handler.SupportFeature{}
		}
	}
	out.People = people
	if who.can(permFeaturesView) {
		out.Flags = featureflag.All()
		if o.id != DefaultOrg {
			rows, ok := m.flagRows(ctx)
			if !ok {
				consoleError(w, http.StatusInternalServerError, "could not read the flags")
				return
			}
			acc := m.flagAccount(ctx, rows, o.id, who.text(a.Name))
			out.Account = &acc
		}
	}
	if who.can(permPlansView) {
		if out.Plan, err = m.consolePlanOf(ctx, o); err != nil {
			consoleError(w, http.StatusInternalServerError, "could not read the plans")
			return
		}
	}
	if who.can(permSupportLogView) {
		names := m.personNames(ctx)
		if out.Log, err = m.supportLog(ctx, `WHERE org_id = ?`, o.id); err != nil {
			consoleError(w, http.StatusInternalServerError, "could not read the log")
			return
		}
		if out.Actions, err = m.actions(ctx, o.id); err != nil {
			consoleError(w, http.StatusInternalServerError, "could not read the log")
			return
		}
		for i := range out.Log {
			out.Log[i].redact(who, names)
		}
		for i := range out.Actions {
			out.Actions[i].redact(who, o.id, names)
		}
	}
	consoleJSON(w, http.StatusOK, out)
}

// personNames looks up what a person in an account is called, for a log that stored their
// address: a viewer without contact details is still told who it was about. Each account
// is asked once.
func (m *Manager) personNames(ctx context.Context) func(org int64, userID string) string {
	seen := map[int64]map[string]string{}
	return func(org int64, userID string) string {
		if userID == "" {
			return ""
		}
		if seen[org] == nil {
			seen[org] = map[string]string{}
			if o := m.get(org); o != nil {
				if s, err := o.handler.Summary(ctx); err == nil {
					for _, u := range s.Users {
						seen[org][u.ID] = u.Name
					}
				}
			}
		}
		return seen[org][userID]
	}
}

// ── what was done: the central record ───────────────────────────────────────

type consoleAction struct {
	Operator string `json:"operator"`
	Action   string `json:"action"`
	User     string `json:"user_email"` // empty without contact details
	UserName string `json:"user_name"`
	Detail   string `json:"detail"`
	Before   string `json:"before"`
	After    string `json:"after"`
	At       string `json:"at"`
	userID   string
}

// redact names the person and narrows the entry to what the viewer may read.
func (a *consoleAction) redact(who consoleViewer, org int64, names func(int64, string) string) {
	a.UserName = who.text(names(org, a.userID))
	a.User, a.Detail = who.address(a.User), who.text(a.Detail)
}

// consoleRecord is one console action as it is about to be done: who it is for, what, and
// how things stand before and after.
type consoleRecord struct {
	action        string
	org           int64
	orgName       string
	user          handler.SupportUser
	detail        string
	before, after string
}

// note writes one console action to the central record before it is done: an action that
// cannot be recorded does not happen. It returns the row, for amend. Nothing in the console
// edits or removes a line of the record.
func (m *Manager) note(ctx context.Context, operator string, rec consoleRecord) (int64, error) {
	res, err := m.central.ExecContext(ctx, `
		INSERT INTO console_actions (operator, action, org_id, org_name, user_id, user_email, detail, before_state, after_state, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		operator, rec.action, rec.org, rec.orgName, rec.user.ID, rec.user.Email, rec.detail, rec.before, rec.after, now())
	if err != nil {
		m.logger.ErrorContext(ctx, "console: write the record", "error", err)
		return 0, err
	}
	// The detail of an invitation names a person: the server's log gets ids only.
	m.logger.InfoContext(ctx, "console: "+rec.action, "operator", operator, "organisation", rec.org, "user", rec.user.ID)
	return res.LastInsertId()
}

// amend adds how a recorded action ended when it did not go through: nothing changed.
func (m *Manager) amend(ctx context.Context, id int64, outcome string) {
	if _, err := m.central.ExecContext(ctx,
		`UPDATE console_actions SET detail = detail || ?, after_state = before_state WHERE id = ?`, " ("+outcome+")", id); err != nil {
		m.logger.ErrorContext(ctx, "console: write the record", "error", err)
	}
}

func (m *Manager) actions(ctx context.Context, org int64) ([]consoleAction, error) {
	rows, err := m.central.QueryContext(ctx, `
		SELECT operator, action, user_id, user_email, detail, before_state, after_state, at FROM console_actions
		WHERE org_id = ? ORDER BY id DESC LIMIT 100`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []consoleAction{}
	for rows.Next() {
		var a consoleAction
		if err := rows.Scan(&a.Operator, &a.Action, &a.userID, &a.User, &a.Detail, &a.Before, &a.After, &a.At); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// person reads the {user} of a console route that acts on one person.
func person(r *http.Request) string { return clip(r.PathValue("user"), 80) }

// ── a person's own feature switch ───────────────────────────────────────────

// consoleSetPersonFlag handles PUT /v1/console/customers/{id}/people/{user}/flags. Body:
// {"flag": key, "state": "on" | "off" | "default"}; "default" removes the person's own
// switch, so they follow their account again. It changes that one person, in that one
// organisation, through the organisation's own handler.
func (m *Manager) consoleSetPersonFlag(w http.ResponseWriter, r *http.Request, viewer consoleViewer) {
	operator := viewer.login
	o, a, ok := m.customer(w, r)
	if !ok {
		return
	}
	var req struct {
		Flag  string `json:"flag"`
		State string `json:"state"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil || json.Unmarshal(body, &req) != nil {
		consoleError(w, http.StatusBadRequest, "flag and state are required")
		return
	}
	k := featureflag.Key(req.Flag)
	if _, known := featureflag.Lookup(k); !known {
		consoleError(w, http.StatusNotFound, "no such feature flag")
		return
	}
	var st featureflag.State
	switch req.State {
	case "on":
		st = featureflag.On
	case "off":
		st = featureflag.Off
	case "default":
	default:
		consoleError(w, http.StatusBadRequest, "state must be on, off or default")
		return
	}
	ctx := r.Context()
	// Who it is for is settled before anything is recorded or changed.
	var who handler.SupportUser
	people, err := o.handler.Summary(ctx)
	if err == nil {
		for _, u := range people.Users {
			if u.ID == person(r) {
				who = u
			}
		}
	}
	if who.ID == "" {
		consoleError(w, http.StatusNotFound, "that person is not in the account")
		return
	}
	// What they had, for the record: their own switch, or none ("default").
	members, err := o.handler.SupportMembers(ctx)
	if err != nil {
		m.logger.ErrorContext(ctx, "console: people", "organisation", o.id, "error", err)
		consoleError(w, http.StatusInternalServerError, "could not change that")
		return
	}
	was := "default"
	for _, p := range members {
		for _, f := range p.Features {
			if p.ID == who.ID && f.Key == k && f.Own != "" {
				was = string(f.Own)
			}
		}
	}
	rec, err := m.note(ctx, operator, consoleRecord{action: "feature", org: o.id, orgName: a.Name, user: who,
		detail: string(k) + ": " + req.State, before: was, after: req.State})
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not change that")
		return
	}
	if _, err := o.handler.SetPersonFlag(ctx, who.ID, k, st, operator); err != nil {
		m.amend(ctx, rec, "not done")
		if errors.Is(err, handler.ErrNoSuchUser) {
			consoleError(w, http.StatusNotFound, "that person is not in the account")
			return
		}
		m.logger.ErrorContext(ctx, "console: set a person's flag", "organisation", o.id, "error", err)
		consoleError(w, http.StatusInternalServerError, "could not change that")
		return
	}
	m.consoleCustomerPage(w, r, viewer)
}

// ── a password-reset email ──────────────────────────────────────────────────

// consoleSendReset handles POST /v1/console/customers/{id}/people/{user}/reset: the person
// is emailed the ordinary "Forgot password" link, by their organisation's own handler and
// mailer. The console never sees, sets or answers with a password, the token or the link.
func (m *Manager) consoleSendReset(w http.ResponseWriter, r *http.Request, viewer consoleViewer) {
	operator := viewer.login
	o, a, ok := m.customer(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var who handler.SupportUser
	if people, err := o.handler.Summary(ctx); err == nil {
		for _, u := range people.Users {
			if u.ID == person(r) {
				who = u
			}
		}
	}
	if who.ID == "" {
		consoleError(w, http.StatusNotFound, "that person is not in the account")
		return
	}
	rec, err := m.note(ctx, operator, consoleRecord{action: "password_reset", org: o.id, orgName: a.Name, user: who,
		detail: "password-reset email", before: "not sent", after: "sent"})
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not send the email")
		return
	}
	// A browser that goes away half way must not stop an email that was recorded as sent.
	_, err = o.handler.SendPasswordResetTo(context.WithoutCancel(ctx), who.ID)
	switch {
	case errors.Is(err, handler.ErrNoSuchUser):
		m.amend(ctx, rec, "not sent")
		consoleError(w, http.StatusNotFound, "that person is not in the account")
	case errors.Is(err, handler.ErrNoPasswordSignIn):
		m.amend(ctx, rec, "not sent: no password sign-in")
		consoleError(w, http.StatusConflict, "This person does not sign in with a password, so there is nothing to reset. No email was sent.")
	case errors.Is(err, handler.ErrNoMail):
		m.amend(ctx, rec, "not sent: the account cannot send email")
		consoleError(w, http.StatusConflict, "This account cannot send email: it has no mail settings of its own and the BookMeet sender is not set. No email was sent.")
	case err != nil:
		m.amend(ctx, rec, "not sent: sending failed")
		consoleError(w, http.StatusBadGateway, "The email could not be sent: the account's mail server did not take it. Nothing reached the person.")
	default:
		consoleJSON(w, http.StatusOK, map[string]any{"sent": true, "to": viewer.address(who.Email)})
	}
}

// ── "Sign in as" ────────────────────────────────────────────────────────────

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

// consoleSignInAs handles POST /v1/console/customers/{id}/people/{user}/support. Body:
// {"reason": why}, which is required and goes in the log. It starts a "Sign in as" session
// in that organisation, writes the start to the central log with the operator's login, and
// answers with a one-time address in the customer app that opens it (console_handoff.go).
// The console is another origin and sets no cookie.
func (m *Manager) consoleSignInAs(w http.ResponseWriter, r *http.Request, viewer consoleViewer) {
	operator := viewer.login
	o, a, ok := m.customer(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var req struct {
		Reason string `json:"reason"`
	}
	body, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	readOK := readErr == nil && json.Unmarshal(body, &req) == nil
	reason := strings.Join(strings.Fields(req.Reason), " ")
	if !readOK || reason == "" || len(reason) > maxReason {
		consoleError(w, http.StatusBadRequest, "Say why you are signing in as this person (up to 300 characters). It goes in the log.")
		return
	}
	m.sweepHandoffs(ctx)
	id, user, expires, err := o.handler.StartSupportSession(ctx, person(r), operator, a.Name)
	if errors.Is(err, handler.ErrNoSuchUser) {
		consoleError(w, http.StatusNotFound, "that person is not in the account")
		return
	}
	if err != nil {
		m.logger.ErrorContext(ctx, "console: sign in as", "organisation", o.id, "error", err)
		consoleError(w, http.StatusInternalServerError, "could not sign in as that person")
		return
	}
	// No log line, no session: the record is part of the feature, not a nicety.
	if _, err := m.central.ExecContext(ctx, `
		INSERT INTO support_log (operator, org_id, org_name, user_id, user_email, session_hash, started_at, expires_at, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		operator, o.id, a.Name, user.ID, user.Email, sessionHash(id), now(), expires.Format(time.RFC3339), reason); err != nil {
		o.handler.EndSupportSession(ctx, id)
		m.logger.ErrorContext(ctx, "console: write support log", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not sign in as that person")
		return
	}
	// The permission is read once more, now that the session is in the log: if it was taken
	// away while this was being done, the change either ends this session itself
	// (endSupportNoLongerAllowed) or is seen here.
	if still, listed, err := m.viewer(ctx, operator); err != nil || !listed || !still.can(permSignInAsUse) {
		o.handler.EndSupportSession(ctx, id)
		m.supportEnded(ctx, id)
		consoleError(w, http.StatusForbidden, "Not allowed")
		return
	}
	address, opensUntil, err := m.newHandoff(ctx, o.id, id)
	if err != nil {
		// A session nobody can open is ended at once, and the log says so.
		o.handler.EndSupportSession(ctx, id)
		m.supportEnded(ctx, id)
		m.logger.ErrorContext(ctx, "console: hand-off", "error", err)
		consoleError(w, http.StatusInternalServerError, "could not sign in as that person")
		return
	}
	m.logger.InfoContext(ctx, "console: signed in as a user", "operator", operator, "organisation", o.id, "user", user.ID)
	consoleJSON(w, http.StatusOK, map[string]any{
		"user": viewer.user(user), "organisation": viewer.text(a.Name),
		"open":        address, // works once, until open_until
		"open_until":  opensUntil.Format(time.RFC3339),
		"expires_at":  expires.Format(time.RFC3339),
		"length_mins": int(handler.SupportSessionLength.Minutes()),
	})
}

// maxReason is how long the reason for a "Sign in as" may be.
const maxReason = 300

// supportEnded writes the end of a "Sign in as" session: the operator ended it or signed
// out, or the person or an admin revoked the person's sessions.
func (m *Manager) supportEnded(ctx context.Context, sessionID string) {
	m.supportEndedHashed(ctx, sessionHash(sessionID))
}

func (m *Manager) supportEndedHashed(ctx context.Context, hash string) {
	if _, err := m.central.ExecContext(ctx,
		`UPDATE support_log SET ended_at = ? WHERE session_hash = ? AND ended_at = ''`, now(), hash); err != nil {
		m.logger.ErrorContext(ctx, "console: write support log", "error", err)
	}
}

type supportLogEntry struct {
	Operator     string `json:"operator"`
	Organisation int64  `json:"organisation"`
	Name         string `json:"organisation_name"`
	User         string `json:"user_email"` // empty without contact details
	UserName     string `json:"user_name"`
	Reason       string `json:"reason"` // empty for entries from before a reason was asked
	StartedAt    string `json:"started_at"`
	EndedAt      string `json:"ended_at"`
	How          string `json:"how"` // active | returned (ended early) | expired
	userID       string
}

// redact names the person and narrows the entry to what the viewer may read.
func (e *supportLogEntry) redact(who consoleViewer, names func(int64, string) string) {
	e.Name, e.Reason = who.text(e.Name), who.text(e.Reason)
	e.UserName = who.text(names(e.Organisation, e.userID))
	e.User = who.address(e.User)
}

// supportLog reads the newest "Sign in as" entries. where is one of this file's own
// constant clauses, never anything from a request.
func (m *Manager) supportLog(ctx context.Context, where string, args ...any) ([]supportLogEntry, error) {
	rows, err := m.central.QueryContext(ctx, `
		SELECT operator, org_id, org_name, user_id, user_email, started_at, expires_at, ended_at, reason
		FROM support_log `+where+` ORDER BY id DESC LIMIT 200`, args...) // #nosec G202 -- where is a constant from this file
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []supportLogEntry{}
	current := time.Now().UTC().Format(time.RFC3339)
	for rows.Next() {
		var e supportLogEntry
		var expires string
		if err := rows.Scan(&e.Operator, &e.Organisation, &e.Name, &e.userID, &e.User, &e.StartedAt, &expires, &e.EndedAt, &e.Reason); err != nil {
			return nil, err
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
	return out, rows.Err()
}

func (m *Manager) consoleSupportLog(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	log, err := m.supportLog(r.Context(), ``)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the log")
		return
	}
	names := m.personNames(r.Context())
	for i := range log {
		log[i].redact(who, names)
	}
	// What was done for no one account: switches for all accounts, and invitations.
	actions, err := m.actions(r.Context(), allAccounts)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the log")
		return
	}
	for i := range actions {
		actions[i].redact(who, allAccounts, names)
	}
	consoleJSON(w, http.StatusOK, map[string]any{"log": log, "actions": actions})
}
