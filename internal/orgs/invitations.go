package orgs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/calnode/calnode/internal/handler"
)

// An invitation lets one named person create their own account (an organisation they
// own) without waiting for approval. Only the operator makes one, in the console, and
// hands the link over themself: BookMeet sends nothing.
//
//   - The address is the one the operator typed. The person cannot change it, so nobody
//     gets an account under an address the operator did not vouch for.
//   - The link works once, for 14 days, and can be withdrawn. Only its SHA-256 is kept,
//     so the link is shown once, when it is made.
//   - Creating the account is orgs.Create, the same as `calnode org create`.
//
// docs/agent-notes/operator-console.md.

const invitationSchema = `
CREATE TABLE IF NOT EXISTS account_invitations (
    id         INTEGER PRIMARY KEY,
    token_hash TEXT NOT NULL UNIQUE,     -- SHA-256 of the link's token, never the token
    name       TEXT NOT NULL,            -- who it is for, as the operator wrote it
    email      TEXT NOT NULL,            -- the address the account will have
    created_by TEXT NOT NULL,            -- the operator's email
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    used_at    TEXT NOT NULL DEFAULT '', -- set when the account is being made
    revoked_at TEXT NOT NULL DEFAULT '',
    org_id     INTEGER NOT NULL DEFAULT 0 -- the account it made
);`

// InvitationLife is how long an invitation can be used.
const InvitationLife = 14 * 24 * time.Hour

// joinMu lets one account be created at a time: each takes tens of megabytes for a
// moment (memory_test.go).
var joinMu sync.Mutex

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

type consoleInvitation struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	CreatedAt    string `json:"created_at"`
	ExpiresAt    string `json:"expires_at"`
	Status       string `json:"status"` // waiting | used | expired | withdrawn
	Organisation int64  `json:"organisation,omitempty"`
}

func invitationStatus(used, revoked, expires string, at time.Time) string {
	switch {
	case used != "":
		return "used"
	case revoked != "":
		return "withdrawn"
	}
	if t, err := time.Parse(time.RFC3339, expires); err != nil || !at.Before(t) {
		return "expired"
	}
	return "waiting"
}

// invitationList is the newest invitations as this viewer may read them: an invited
// person's address is a contact detail.
func (m *Manager) invitationList(r *http.Request, who consoleViewer) ([]consoleInvitation, error) {
	rows, err := m.central.QueryContext(r.Context(), `
		SELECT id, name, email, created_at, expires_at, used_at, revoked_at, org_id
		FROM account_invitations ORDER BY id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []consoleInvitation{}
	at := time.Now()
	for rows.Next() {
		var i consoleInvitation
		var used, revoked string
		if err := rows.Scan(&i.ID, &i.Name, &i.Email, &i.CreatedAt, &i.ExpiresAt, &used, &revoked, &i.Organisation); err != nil {
			return nil, err
		}
		i.Status = invitationStatus(used, revoked, i.ExpiresAt, at)
		i.Name, i.Email = who.text(i.Name), who.address(i.Email)
		out = append(out, i)
	}
	return out, rows.Err()
}

func (m *Manager) consoleInvitations(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	list, err := m.invitationList(r, who)
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not list invitations")
		return
	}
	consoleJSON(w, http.StatusOK, map[string]any{"invitations": list})
}

// emailTaken reports whether an address already signs in to some account. Each loaded
// organisation is asked, and the central index covers one that is not loaded.
func (m *Manager) emailTaken(ctx context.Context, email string) (bool, error) {
	for _, o := range m.loaded() {
		if o.handler.Owns(ctx, handler.CredEmail, email) {
			return true, nil
		}
	}
	var n int
	err := m.central.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM memberships WHERE email = ?`, email).Scan(&n)
	return n > 0, err
}

// consoleInvite makes an invitation and answers with its link, the only time it is shown.
func (m *Manager) consoleInvite(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	operator := who.login
	var req struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil || json.Unmarshal(body, &req) != nil {
		consoleError(w, http.StatusBadRequest, "name and email are required")
		return
	}
	link, _, status, problem := m.makeInvitation(r.Context(), operator, req.Name, req.Email)
	if problem != "" {
		consoleError(w, status, problem)
		return
	}
	list, _ := m.invitationList(r, who)
	consoleJSON(w, http.StatusOK, map[string]any{"link": link, "invitations": list})
}

// makeInvitation makes one invitation and returns its link (the only time it exists) and
// its row. A problem is said for the operator, with the status to answer it with.
func (m *Manager) makeInvitation(ctx context.Context, operator, name, email string) (link string, id int64, status int, problem string) {
	name = strings.TrimSpace(name)
	email = strings.ToLower(strings.TrimSpace(email))
	if name == "" || len(name) > 120 {
		return "", 0, http.StatusBadRequest, "say who the invitation is for"
	}
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > 254 {
		return "", 0, http.StatusBadRequest, "that is not an email address"
	}
	taken, err := m.emailTaken(ctx, email)
	if err != nil {
		return "", 0, http.StatusInternalServerError, "could not make the invitation"
	}
	if taken {
		return "", 0, http.StatusConflict, "that address already has an account"
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", 0, http.StatusInternalServerError, "could not make the invitation"
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	at := time.Now().UTC()
	// In the record before it is made; never the link or its token.
	rec, err := m.note(ctx, operator, consoleRecord{action: "invitation", user: handler.SupportUser{Email: email},
		detail: "invitation for " + name, before: "none", after: "waiting"})
	if err != nil {
		return "", 0, http.StatusInternalServerError, "could not make the invitation"
	}
	res, err := m.central.ExecContext(ctx, `
		INSERT INTO account_invitations (token_hash, name, email, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		tokenHash(token), name, email, operator, at.Format(time.RFC3339), at.Add(InvitationLife).Format(time.RFC3339))
	if err == nil {
		id, err = res.LastInsertId()
	}
	if err != nil {
		m.amend(ctx, rec, "not made")
		m.logger.ErrorContext(ctx, "console: invitation", "error", err)
		return "", 0, http.StatusInternalServerError, "could not make the invitation"
	}
	m.logger.InfoContext(ctx, "console: invitation made", "operator", operator)
	return strings.TrimRight(m.cfg.BaseURL, "/") + "/join/" + token, id, http.StatusOK, ""
}

// consoleWithdrawInvitation stops an unused invitation from working. The row is kept.
func (m *Manager) consoleWithdrawInvitation(w http.ResponseWriter, r *http.Request, who consoleViewer) {
	operator := who.login
	var req struct {
		ID int64 `json:"id"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil || json.Unmarshal(body, &req) != nil || req.ID == 0 {
		consoleError(w, http.StatusBadRequest, "id is required")
		return
	}
	// Only an invitation still waiting is recorded and withdrawn.
	var name, email string
	if err := m.central.QueryRowContext(r.Context(), `
		SELECT name, email FROM account_invitations WHERE id = ? AND used_at = '' AND revoked_at = ''`, req.ID).
		Scan(&name, &email); err != nil {
		consoleError(w, http.StatusConflict, "that invitation was already used or withdrawn")
		return
	}
	rec, err := m.note(r.Context(), operator, consoleRecord{action: "invitation_withdrawn", user: handler.SupportUser{Email: email},
		detail: "invitation for " + name, before: "waiting", after: "withdrawn"})
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not withdraw the invitation")
		return
	}
	res, err := m.central.ExecContext(r.Context(), `
		UPDATE account_invitations SET revoked_at = ? WHERE id = ? AND used_at = '' AND revoked_at = ''`,
		now(), req.ID)
	if err != nil {
		m.amend(r.Context(), rec, "not withdrawn")
		consoleError(w, http.StatusInternalServerError, "could not withdraw the invitation")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		m.amend(r.Context(), rec, "not withdrawn")
		consoleError(w, http.StatusConflict, "that invitation was already used or withdrawn")
		return
	}
	m.logger.InfoContext(r.Context(), "console: invitation withdrawn", "operator", operator, "invitation", req.ID)
	list, _ := m.invitationList(r, who)
	consoleJSON(w, http.StatusOK, map[string]any{"invitations": list})
}

// invitation finds a usable invitation by its link's token.
func (m *Manager) invitation(r *http.Request) (id int64, name, email string, ok bool) {
	token := r.PathValue("token")
	if len(token) < 40 || len(token) > 64 {
		return 0, "", "", false
	}
	var used, revoked, expires string
	if err := m.central.QueryRowContext(r.Context(), `
		SELECT id, name, email, used_at, revoked_at, expires_at FROM account_invitations WHERE token_hash = ?`,
		tokenHash(token)).Scan(&id, &name, &email, &used, &revoked, &expires); err != nil {
		return 0, "", "", false
	}
	if invitationStatus(used, revoked, expires, time.Now()) != "waiting" {
		return 0, "", "", false
	}
	return id, name, email, true
}

type joinPage struct {
	Name, Email, Account, Timezone string
	Error                          string
	Gone, Done                     bool
}

func (m *Manager) joinRender(w http.ResponseWriter, status int, p joinPage) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex")
	w.WriteHeader(status)
	if err := joinTemplate.Execute(w, p); err != nil {
		m.logger.Error("join: render", "error", err)
	}
}

// joinForm shows the page an invitation link opens.
func (m *Manager) joinForm(w http.ResponseWriter, r *http.Request) {
	_, name, email, ok := m.invitation(r)
	if !ok {
		m.joinRender(w, http.StatusNotFound, joinPage{Gone: true})
		return
	}
	m.joinRender(w, http.StatusOK, joinPage{Name: name, Email: email})
}

// joinCreate makes the invited person's account: an organisation of their own, with them
// as its owner. The invitation is taken first, so two submissions make one account.
func (m *Manager) joinCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	id, invited, email, ok := m.invitation(r)
	if !ok || r.ParseForm() != nil {
		m.joinRender(w, http.StatusNotFound, joinPage{Gone: true})
		return
	}
	p := joinPage{
		Name:     strings.TrimSpace(r.PostForm.Get("name")),
		Email:    email,
		Account:  strings.TrimSpace(r.PostForm.Get("account")),
		Timezone: strings.TrimSpace(r.PostForm.Get("timezone")),
	}
	password := r.PostForm.Get("password")
	if p.Name == "" {
		p.Name = invited
	}
	if _, err := time.LoadLocation(p.Timezone); err != nil || p.Timezone == "" || p.Timezone == "Local" {
		p.Timezone = "UTC"
	}
	switch {
	case len(p.Name) > 120 || len(p.Account) > 120:
		p.Error = "That name is too long."
	case len(password) < 8:
		p.Error = "Choose a password of at least 8 characters."
	case len(password) > 72:
		p.Error = "Choose a password of 72 characters or fewer."
	}
	if p.Error != "" {
		m.joinRender(w, http.StatusBadRequest, p)
		return
	}

	// A browser that goes away half way must not leave the invitation spent and no account.
	ctx := context.WithoutCancel(r.Context())
	joinMu.Lock()
	defer joinMu.Unlock()
	if taken, err := m.emailTaken(ctx, email); err != nil || taken {
		p.Error = "This address already has an account. Sign in instead."
		m.joinRender(w, http.StatusConflict, p)
		return
	}
	res, err := m.central.ExecContext(ctx, `
		UPDATE account_invitations SET used_at = ? WHERE id = ? AND used_at = '' AND revoked_at = ''`, now(), id)
	if n, _ := rowsAffected(res, err); n != 1 {
		m.joinRender(w, http.StatusNotFound, joinPage{Gone: true})
		return
	}
	org, err := Create(ctx, m.central, &m.cfg, m.secrets, p.Account,
		Owner{Name: p.Name, Email: email, Password: password, Timezone: p.Timezone}, m.logger)
	if err != nil {
		// The invitation is given back so the person can try again. The half-made
		// organisation stays "not ready" and is never served.
		_, _ = m.central.ExecContext(ctx, `UPDATE account_invitations SET used_at = '' WHERE id = ?`, id)
		m.logger.ErrorContext(ctx, "join: create account", "invitation", id, "error", err)
		p.Error = "Something went wrong creating your account. Please try again."
		m.joinRender(w, http.StatusInternalServerError, p)
		return
	}
	if _, err := m.central.ExecContext(ctx, `UPDATE account_invitations SET org_id = ? WHERE id = ?`, org, id); err != nil {
		m.logger.ErrorContext(ctx, "join: record account", "invitation", id, "error", err)
	}
	m.Reload(ctx)
	m.logger.InfoContext(ctx, "join: account created", "invitation", id, "organisation", org)
	m.joinRender(w, http.StatusOK, joinPage{Name: p.Name, Email: email, Done: true})
}

func rowsAffected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	if res == nil {
		return 0, errors.New("no result")
	}
	return res.RowsAffected()
}

// The page is the service's own, not an organisation's, so it carries its own few styles:
// nothing is loaded from elsewhere and the link is never sent on as a referrer.
var joinTemplate = template.Must(template.New("join").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta name="referrer" content="no-referrer">
<title>Join BookMeet</title>
<style>
:root { color-scheme: light dark; --bg:#fafafa; --card:#fff; --fg:#18181b; --muted:#6b7280; --line:#e4e4e7; --accent:#18181b; --on:#fff; --bad:#b91c1c; }
@media (prefers-color-scheme: dark) { :root { --bg:#0b0b0d; --card:#161618; --fg:#f4f4f5; --muted:#a1a1aa; --line:#2a2a2e; --accent:#f4f4f5; --on:#18181b; --bad:#f87171; } }
* { box-sizing: border-box; }
body { margin:0; background:var(--bg); color:var(--fg); font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif; }
main { max-width:26rem; margin:0 auto; padding:2.5rem 1rem; }
.card { background:var(--card); border:1px solid var(--line); border-radius:12px; padding:1.5rem; }
h1 { font-size:1.375rem; margin:0 0 .25rem; }
p { margin:.25rem 0 1rem; color:var(--muted); }
label { display:block; font-size:.875rem; font-weight:600; margin:1rem 0 .25rem; }
input { width:100%; padding:.625rem .75rem; border:1px solid var(--line); border-radius:8px; background:transparent; color:inherit; font:inherit; }
input[readonly] { color:var(--muted); }
small { display:block; color:var(--muted); font-size:.8125rem; margin-top:.25rem; }
button, a.button { display:block; width:100%; margin-top:1.5rem; padding:.75rem; border:0; border-radius:8px; background:var(--accent); color:var(--on); font:inherit; font-weight:600; text-align:center; text-decoration:none; cursor:pointer; }
.error { color:var(--bad); margin:0 0 .5rem; }
</style>
</head>
<body>
<main>
<div class="card">
{{if .Gone}}
<h1>This invitation can't be used</h1>
<p>It may have been used already, withdrawn, or it ran out. Ask the person who invited you for a new one.</p>
{{else if .Done}}
<h1>Your account is ready</h1>
<p>Sign in with {{.Email}} and the password you just chose.</p>
<a class="button" href="/admin/login">Sign in</a>
{{else}}
<h1>Welcome to BookMeet</h1>
<p>You've been invited to create your own account.</p>
{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
<form method="post" autocomplete="on">
<label for="email">Email</label>
<input id="email" type="email" value="{{.Email}}" readonly autocomplete="username">
<small>This is the address you were invited with. You'll sign in with it.</small>
<label for="name">Your name</label>
<input id="name" name="name" value="{{.Name}}" required maxlength="120" autocomplete="name">
<label for="account">Account name</label>
<input id="account" name="account" value="{{.Account}}" maxlength="120" placeholder="Optional: your business or team">
<label for="password">Password</label>
<input id="password" name="password" type="password" required minlength="8" maxlength="72" autocomplete="new-password">
<small>At least 8 characters.</small>
<input id="timezone" name="timezone" type="hidden" value="{{.Timezone}}">
<button type="submit">Create my account</button>
</form>
<script>
try { var z = Intl.DateTimeFormat().resolvedOptions().timeZone; if (z) document.getElementById('timezone').value = z; } catch (e) {}
</script>
{{end}}
</div>
</main>
</body>
</html>`))
