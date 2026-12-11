package orgs

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/server"
)

// Beta signups: people with no account asking to be told when the beta opens. They are the
// service's, not an organisation's, so they live in the central database. The homepage's
// form writes them (POST /beta, public); only the console reads them.

const betaSchema = `
CREATE TABLE IF NOT EXISTS beta_signups (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    email        TEXT NOT NULL UNIQUE,     -- lower case; signing up again updates the row
    ai_app       TEXT NOT NULL DEFAULT '', -- the keys of betaApps, comma-joined
    current_tool TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL             -- the first time they signed up
);`

// betaApps are the assistants the form offers, in the form's order.
var betaApps = []struct{ key, label string }{
	{"claude", "Claude"}, {"chatgpt", "ChatGPT"}, {"gemini", "Gemini"}, {"grok", "Grok"},
	{"muse", "Muse"}, {"copilot", "Microsoft Copilot"}, {"other", "Other"},
}

// knownApps keeps the chosen keys that are on the list, once each, in the list's order.
func knownApps(chosen []string) []string {
	out := []string{}
	for _, a := range betaApps {
		if slices.Contains(chosen, a.key) {
			out = append(out, a.key)
		}
	}
	return out
}

func appLabels(stored string) []string {
	keys := strings.Split(stored, ",")
	out := []string{}
	for _, a := range betaApps {
		if slices.Contains(keys, a.key) {
			out = append(out, a.label)
		}
	}
	return out
}

const (
	betaMaxBody = 8 << 10
	// betaMinFill is quicker than a person types a name and an address.
	betaMinFill = 2 * time.Second
	betaMaxAge  = 30 * 24 * time.Hour
	// betaPerAddress is how many tries one address gets in betaWindow.
	betaPerAddress = 10
	betaWindow     = 10 * time.Minute
)

type betaForm struct {
	Name        string   `json:"name"`
	Email       string   `json:"email"`
	AI          []string `json:"ai"`
	CurrentTool string   `json:"current_tool"`
	Stamp       string   `json:"t"`
	Honeypot    string   `json:"hp_extra"`
}

// oneLine is typed text as it is stored: no control characters, single spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))), " ")
}

// betaEmail is an address as it is stored, or "" when it is not one.
func betaEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return ""
	}
	_, domain, _ := strings.Cut(s, "@")
	if !strings.Contains(domain, ".") || strings.HasSuffix(domain, ".") || strings.ContainsAny(s, " \t,;<>\"") {
		return ""
	}
	return s
}

// fromThisSite reports whether a browser says the request came from this site's own page.
// The form needs no cookie, so this only stops another site sending it for its visitors.
func fromThisSite(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	return true
}

func (m *Manager) betaLimit(next http.HandlerFunc) http.HandlerFunc {
	return server.RateLimit(betaPerAddress, betaWindow)(next)
}

// betaSignup handles POST /beta on the public listener. The homepage's script sends JSON
// and reads JSON back; without a script the browser posts the form and is sent back to
// the homepage, which says how it went.
func (m *Manager) betaSignup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	asJSON := strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
	answer := func(status int, problem string) {
		if !asJSON {
			to := "/?beta=ok#beta"
			if problem != "" {
				to = "/?beta=check#beta"
			}
			http.Redirect(w, r, to, http.StatusSeeOther)
			return
		}
		if problem != "" {
			consoleError(w, status, problem)
			return
		}
		consoleJSON(w, status, map[string]bool{"ok": true})
	}
	if !fromThisSite(r) {
		consoleError(w, http.StatusForbidden, "This form can only be sent from bookmeet.date.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, betaMaxBody)
	var f betaForm
	if asJSON {
		raw, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(raw, &f) != nil {
			answer(http.StatusBadRequest, "That could not be read. Reload the page and try again.")
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			answer(http.StatusBadRequest, "That could not be read. Reload the page and try again.")
			return
		}
		f = betaForm{Name: r.PostForm.Get("name"), Email: r.PostForm.Get("email"), AI: r.PostForm["ai"],
			CurrentTool: r.PostForm.Get("current_tool"), Stamp: r.PostForm.Get("t"), Honeypot: r.PostForm.Get("hp_extra")}
	}
	if f.Honeypot != "" {
		answer(http.StatusBadRequest, "That could not be sent. Email support@bookmeet.date instead.")
		return
	}
	written, ok := handler.BetaStampTime(f.Stamp)
	if age := time.Since(written); !ok || age > betaMaxAge {
		answer(http.StatusConflict, "This page has been open too long. Reload it and send the form again.")
		return
	} else if age < betaMinFill {
		answer(http.StatusConflict, "That was quick. Wait a moment, then send it again.")
		return
	}
	name, tool, email := oneLine(f.Name), oneLine(f.CurrentTool), betaEmail(f.Email)
	switch {
	case name == "" || utf8.RuneCountInString(name) > 120:
		answer(http.StatusBadRequest, "Enter your name.")
		return
	case email == "":
		answer(http.StatusBadRequest, "Enter an email address like name@example.com.")
		return
	case utf8.RuneCountInString(tool) > 200:
		answer(http.StatusBadRequest, "Keep the scheduling answer under 200 characters.")
		return
	}
	if _, err := m.central.ExecContext(r.Context(), `
		INSERT INTO beta_signups (name, email, ai_app, current_tool, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (email) DO UPDATE SET name = excluded.name, ai_app = excluded.ai_app, current_tool = excluded.current_tool`,
		name, email, strings.Join(knownApps(f.AI), ","), tool, now()); err != nil {
		m.logger.ErrorContext(r.Context(), "beta: store a signup", "error", err)
		if !asJSON {
			answer(http.StatusInternalServerError, "not saved")
			return
		}
		consoleError(w, http.StatusInternalServerError, "could not save that")
		return
	}
	// The server's log gets no name or address.
	m.logger.InfoContext(r.Context(), "beta: signup stored")
	answer(http.StatusOK, "")
}

// ── the console's list ──────────────────────────────────────────────────────

type betaRow struct {
	Name        string   `json:"name"`
	Email       string   `json:"email"`
	AI          []string `json:"ai"`
	CurrentTool string   `json:"current_tool"`
	CreatedAt   string   `json:"created_at"`
}

func (m *Manager) betaSignups(ctx context.Context) ([]betaRow, error) {
	rows, err := m.central.QueryContext(ctx,
		`SELECT name, email, ai_app, current_tool, created_at FROM beta_signups ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []betaRow{}
	for rows.Next() {
		var b betaRow
		var apps string
		if err := rows.Scan(&b.Name, &b.Email, &apps, &b.CurrentTool, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.AI = appLabels(apps)
		out = append(out, b)
	}
	return out, rows.Err()
}

// consoleBeta handles GET /v1/console/beta: every signup, newest first.
func (m *Manager) consoleBeta(w http.ResponseWriter, r *http.Request, _ consoleViewer) {
	list, err := m.betaSignups(r.Context())
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the signups")
		return
	}
	consoleJSON(w, http.StatusOK, map[string]any{"signups": list, "total": len(list)})
}

// cell keeps a spreadsheet from running what a stranger typed: a cell that would be read
// as a formula starts with an apostrophe.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// consoleBetaCSV handles GET /v1/console/beta.csv.
func (m *Manager) consoleBetaCSV(w http.ResponseWriter, r *http.Request, _ consoleViewer) {
	list, err := m.betaSignups(r.Context())
	if err != nil {
		consoleError(w, http.StatusInternalServerError, "could not read the signups")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bookmeet-beta-signups.csv"`)
	out := csv.NewWriter(w)
	_ = out.Write([]string{"name", "email", "ai_assistants", "current_tool", "signed_up_utc"})
	for _, b := range list {
		_ = out.Write([]string{cell(b.Name), cell(b.Email), strings.Join(b.AI, "; "), cell(b.CurrentTool), b.CreatedAt})
	}
	out.Flush()
}
