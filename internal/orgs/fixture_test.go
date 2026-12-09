package orgs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/booking"
	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/keyvault"
	"github.com/calnode/calnode/internal/uid"
)

const platformSecret = "orgs-test-platform-secret-0123456789"

// world is a running service with two organisations, each full of data.
type world struct {
	t       *testing.T
	m       *Manager
	h       http.Handler
	cfg     config.Config
	central *sql.DB
	secrets Secrets
	tenants map[int64]*tenant
	// door is the console's own listener, once consoleWorld or doorWorld has opened it.
	door http.Handler
}

// tenant is what one organisation owns. secret strings appear only in its own data and
// are never put in a request by the other side: seeing one there is a leak.
type tenant struct {
	id                                    int64
	tag, secret                           string
	email, password                       string
	userID, session, apiKey               string
	slug, handle, teamSlug, teamID        string
	questionID, ruleID, overrideID, group string
	bookingID, manageToken                string
	webhookID, inviteID, inviteToken      string
	linkID, linkToken, approvalToken      string
	apiKeyID, connectionID, grantID       string
	recordingID, roomToken                string
	mail                                  *mailbox
}

var requestNumber atomic.Int64

// do sends one request, each from its own address so per-address rate limits never stand
// in for a refusal.
func (w *world) do(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	w.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			w.t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, "http://example.test"+path, rd)
	n := requestNumber.Add(1)
	r.RemoteAddr = fmt.Sprintf("10.%d.%d.%d:4000", (n>>16)&255, (n>>8)&255, n&255)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	w.t.Cleanup(cancel)
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, r.WithContext(ctx))
	return rec
}

func asSession(s string) map[string]string {
	return map[string]string{"Cookie": handler.SessionCookieName + "=" + s}
}

func asKey(k string) map[string]string { return map[string]string{"Authorization": "Bearer " + k} }

// call is a request that has to succeed, returning its JSON.
func (w *world) call(tn *tenant, method, path string, body any) map[string]any {
	w.t.Helper()
	rec := w.do(method, path, body, asKey(tn.apiKey))
	if rec.Code >= 300 {
		w.t.Fatalf("%s: %s %s = %d %s", tn.tag, method, path, rec.Code, rec.Body)
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func (w *world) org(id int64) *organisation { return w.m.get(id) }

func (w *world) exec(id int64, query string, args ...any) {
	w.t.Helper()
	if _, err := w.org(id).db.Exec(query, args...); err != nil {
		w.t.Fatalf("organisation %d: %s: %v", id, query, err)
	}
}

func testConfig(dir, dek string) config.Config {
	return config.Config{
		DatabaseURL:   "sqlite://" + filepath.Join(dir, "calnode.db"),
		DataDir:       dir,
		BaseURL:       "http://example.test",
		EncryptionKey: dek,
	}
}

// startFirst opens organisation 1 the way the program's start-up does.
func startFirst(t *testing.T, dir string) (config.Config, *sql.DB) {
	t.Helper()
	database, err := db.Open("sqlite://" + filepath.Join(dir, "calnode.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	vault, err := keyvault.Open(database, platformSecret, "", true)
	if err != nil {
		t.Fatal(err)
	}
	return testConfig(dir, vault.DEKHex()), database
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func startManager(t *testing.T, cfg config.Config, central, first *sql.DB) *Manager {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	m, err := Start(ctx, &cfg, Secrets{Platform: platformSecret}, central, first, quiet, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		m.Drain()
		// Booking side effects run on their own goroutines.
		time.Sleep(200 * time.Millisecond)
		m.Close()
	})
	return m
}

// newWorld is a running service with organisations 1 and 2, both seeded.
func newWorld(t *testing.T) *world { return newWorldWith(t, nil) }

// newWorldWith is newWorld with the server's configuration changed before it starts.
func newWorldWith(t *testing.T, configure func(*config.Config)) *world {
	t.Helper()
	dir := t.TempDir()
	cfg, first := startFirst(t, dir)
	if configure != nil {
		configure(&cfg)
	}
	l := Layout{DatabaseURL: cfg.DatabaseURL, DataDir: cfg.DataDir}
	central, err := OpenCentral(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { central.Close() })
	secrets := Secrets{Platform: platformSecret}

	one := newTenant(1, "alpha")
	two := newTenant(2, "bravo")
	h := handler.New(first, quiet)
	if one.userID, err = h.CreateOwner(context.Background(), one.secret+" Owner", one.email, one.password, "UTC"); err != nil {
		t.Fatal(err)
	}
	m := startManager(t, cfg, central, first)
	id, err := Create(context.Background(), central, &cfg, secrets, "Bravo",
		Owner{Name: two.secret + " Owner", Email: two.email, Password: two.password}, quiet)
	if err != nil || id != 2 {
		t.Fatalf("create organisation: id %d, %v", id, err)
	}
	m.Reload(context.Background())
	w := &world{t: t, m: m, h: m.Handler(), cfg: cfg, central: central, secrets: secrets,
		tenants: map[int64]*tenant{1: one, 2: two}}
	if err := w.org(2).db.QueryRow(`SELECT id FROM users`).Scan(&two.userID); err != nil {
		t.Fatal(err)
	}
	// The second organisation is seeded and probed through every route, including those a
	// hosted account is refused (settings, API keys, webhooks, invitations), so that the
	// isolation suite keeps covering them. hosted_test.go switches the refusals back on.
	w.org(2).handler.SetHosted(false)
	w.seed(one)
	w.seed(two)
	return w
}

func newTenant(id int64, tag string) *tenant {
	return &tenant{
		id: id, tag: tag, secret: "SECRET" + strings.ToUpper(tag),
		email: tag + "@example.com", password: "correct-horse-" + tag + "-1",
		slug: tag + "-meet", handle: tag + "-person", teamSlug: tag + "-team",
	}
}

// signIn adds a fresh session and API key for the owner, straight into their database.
func (w *world) signIn(tn *tenant) (session, key string) {
	w.t.Helper()
	session = strings.ReplaceAll(uid.New()+uid.New(), "-", "")
	key = "cno_" + strings.ReplaceAll(uid.New()+uid.New(), "-", "")
	w.exec(tn.id, `INSERT INTO sessions (id, user_id, expires_at) VALUES (?, ?, ?)`,
		session, tn.userID, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	w.exec(tn.id, `INSERT INTO api_keys (id, user_id, name, key_hash) VALUES (?, ?, 'test', ?)`,
		uid.New(), tn.userID, sha(key))
	return session, key
}

func (w *world) seed(tn *tenant) {
	t := w.t
	t.Helper()
	ctx := context.Background()
	tn.session, tn.apiKey = w.signIn(tn)
	if err := w.org(tn.id).db.QueryRow(`SELECT id FROM api_keys WHERE key_hash = ?`, sha(tn.apiKey)).Scan(&tn.apiKeyID); err != nil {
		t.Fatal(err)
	}
	str := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }

	w.call(tn, "PATCH", "/v1/users/me", map[string]any{"handle": tn.handle})
	tn.mail = newMailbox(t)
	w.call(tn, "PATCH", "/v1/settings/email", map[string]any{
		"smtp_host": "127.0.0.1", "smtp_port": tn.mail.port,
		"email_from": "book-" + tn.tag + "@example.com", "email_from_name": tn.secret + " mail",
	})
	w.call(tn, "PATCH", "/v1/settings/llm", map[string]any{"enabled": true, "endpoint": "http://127.0.0.1:1/v1", "model": "none", "api_key": "k"})
	w.call(tn, "PATCH", "/v1/settings/assistant", map[string]any{"enabled": true})
	et := w.call(tn, "POST", "/v1/event-types", map[string]any{
		"slug": tn.slug, "name": tn.secret + " meeting", "description": tn.secret + " description",
		"duration_minutes": 30, "location_type": "phone", "location_value": "+1 555 000 1111",
	})
	etID := str(et, "id")
	for day := range 7 {
		rule := w.call(tn, "POST", "/v1/availability-rules", map[string]any{"day_of_week": day, "start_time": "09:00", "end_time": "17:00"})
		tn.ruleID = str(rule, "id")
	}
	tn.group = uid.New()
	tn.overrideID = uid.New()
	w.exec(tn.id, `INSERT INTO availability_overrides (id, user_id, date, is_available, group_id) VALUES (?, ?, '2031-01-02', 0, ?)`,
		tn.overrideID, tn.userID, tn.group)
	q := w.call(tn, "POST", "/v1/event-types/"+tn.slug+"/questions", map[string]any{"label": tn.secret + " question", "type": "text"})
	tn.questionID = str(q, "id")
	team := w.call(tn, "POST", "/v1/teams", map[string]any{"name": tn.secret + " team", "slug": tn.teamSlug})
	tn.teamID = str(team, "id")
	w.call(tn, "POST", "/v1/teams/"+tn.teamID+"/members", map[string]any{"user_id": tn.userID})
	hook := w.call(tn, "POST", "/v1/webhooks", map[string]any{"url": "https://example.com/" + tn.secret, "events": []string{"booking.created"}})
	tn.webhookID = str(hook, "id")

	// A booking, made the way a guest makes one.
	from := time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02")
	rec := w.do("GET", "/v1/event-types/"+tn.slug+"/slots?from="+from+"&to="+from+"&tz=UTC", nil, nil)
	var slots struct {
		Slots []struct {
			Start string `json:"start"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &slots); err != nil || len(slots.Slots) == 0 {
		t.Fatalf("%s: slots: %d %s", tn.tag, rec.Code, rec.Body)
	}
	rec = w.do("POST", "/v1/bookings", map[string]any{
		"event_type_slug": tn.slug, "start_at": slots.Slots[0].Start, "name": tn.secret + " guest",
		"email": "guest-" + tn.tag + "@example.com", "timezone": "UTC",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("%s: book: %d %s", tn.tag, rec.Code, rec.Body)
	}
	if err := w.org(tn.id).db.QueryRow(`SELECT id FROM bookings`).Scan(&tn.bookingID); err != nil {
		t.Fatalf("%s: the booking is not in its organisation: %v", tn.tag, err)
	}
	tok, err := booking.New(w.org(tn.id).db).IssueManageToken(ctx, tn.bookingID)
	if err != nil {
		t.Fatal(err)
	}
	tn.manageToken = tok

	later := time.Now().Add(240 * time.Hour).UTC().Format(time.RFC3339)
	tn.inviteID, tn.inviteToken = uid.New(), tn.tag+"-invite-"+uid.New()
	w.exec(tn.id, `INSERT INTO invite_tokens (id, token_hash, email, created_by, expires_at) VALUES (?, ?, ?, ?, ?)`,
		tn.inviteID, sha(tn.inviteToken), "invitee-"+tn.tag+"@example.com", tn.userID, later)
	tn.approvalToken = tn.tag + "-approval-" + uid.New()
	w.exec(tn.id, `INSERT INTO owner_email_approvals (id, token_hash, user_id, kind, payload, created_at, expires_at) VALUES (?, ?, ?, 'link', '{}', ?, ?)`,
		uid.New(), sha(tn.approvalToken), tn.userID, now(), later)
	tn.connectionID = uid.New()
	w.exec(tn.id, `INSERT INTO calendar_connections (id, user_id, provider, access_token_enc, account_email, calendar_id) VALUES (?, ?, 'google', '', ?, 'primary')`,
		tn.connectionID, tn.userID, tn.secret+"@calendar.example.com")
	tn.recordingID = uid.New()
	w.exec(tn.id, `INSERT INTO recordings (id, booking_id, room, egress_id, status) VALUES (?, ?, ?, ?, 'complete')`,
		tn.recordingID, tn.bookingID, tn.bookingID, tn.secret+"-egress")
	w.exec(tn.id, `INSERT INTO oauth_clients (client_id, client_name, redirect_uris, created_at) VALUES (?, ?, '["https://client.example/cb"]', ?)`,
		tn.tag+"-client", tn.secret+" app", now())
	tn.grantID = uid.New()
	w.exec(tn.id, `INSERT INTO oauth_access_tokens (id, token_hash, refresh_hash, client_id, user_id, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tn.grantID, sha(tn.tag+"-access"), sha(tn.tag+"-refresh"), tn.tag+"-client", tn.userID, later, now())
	_ = etID

	// A personal link, made the way an AI app makes one.
	day := time.Now().UTC().AddDate(0, 0, 5).Format("2006-01-02")
	res := w.tool(tn.apiKey, "create_personal_link", map[string]any{
		"guest_name": tn.secret + " friend", "event_type": tn.slug,
		"windows": []map[string]any{{"date": day, "start": "10:00", "end": "12:00"}},
	})
	if res.isError {
		t.Fatalf("%s: create_personal_link: %s", tn.tag, res.text)
	}
	if err := w.org(tn.id).db.QueryRow(`SELECT id FROM personal_links`).Scan(&tn.linkID); err != nil {
		t.Fatalf("%s: personal link: %v: %s", tn.tag, err, res.text)
	}
	url := w.call(tn, "GET", "/v1/personal-links/"+tn.linkID+"/url", nil)
	u := str(url, "url")
	tn.linkToken = u[strings.LastIndex(u, "/")+1:]

	w.settle()
}

type toolResult struct {
	status  int
	isError bool
	text    string
}

// rpc sends one MCP request through the router.
func (w *world) rpc(key, method string, params any) (int, map[string]any, string) {
	w.t.Helper()
	h := asKey(key)
	h["Accept"] = "application/json, text/event-stream"
	rec := w.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, h)
	body := rec.Body.String()
	payload := body
	for _, line := range strings.Split(body, "\n") {
		if rest, ok := strings.CutPrefix(line, "data: "); ok {
			payload = rest
		}
	}
	out := map[string]any{}
	_ = json.Unmarshal([]byte(payload), &out)
	return rec.Code, out, body
}

func (w *world) tool(key, name string, args any) toolResult {
	w.t.Helper()
	status, out, body := w.rpc(key, "tools/call", map[string]any{"name": name, "arguments": args})
	result, ok := out["result"].(map[string]any)
	isError, _ := result["isError"].(bool)
	return toolResult{status: status, isError: !ok || isError, text: body}
}

// snapshot is everything an organisation holds, apart from the job queue its own worker
// keeps busy and the times credentials were last seen.
func (w *world) snapshot(id int64, skip ...string) map[string]string {
	w.t.Helper()
	database := w.org(id).db
	skip = append(skip, "jobs", "webhook_deliveries", "sessions", "api_keys", "goose_db_version")
	var tables []string
	rows, err := database.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		w.t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			w.t.Fatal(err)
		}
		if !slices.Contains(skip, n) {
			tables = append(tables, n)
		}
	}
	rows.Close()
	out := map[string]string{}
	for _, table := range tables {
		rows, err := database.Query(`SELECT * FROM "` + table + `"`) // #nosec G202 -- test, names from sqlite_master
		if err != nil {
			w.t.Fatal(err)
		}
		cols, _ := rows.Columns()
		var lines []string
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				w.t.Fatal(err)
			}
			var line []string
			for i, c := range cols {
				if c != "last_used_at" {
					line = append(line, fmt.Sprintf("%s=%v", c, vals[i]))
				}
			}
			lines = append(lines, strings.Join(line, "|"))
		}
		rows.Close()
		slices.Sort(lines)
		out[table] = strings.Join(lines, "\n")
	}
	return out
}

// settle waits for the side effects of a booking to finish.
func (w *world) settle() {
	w.t.Helper()
	for id := range w.tenants {
		if w.org(id) == nil {
			continue
		}
		last := fmt.Sprint(w.snapshot(id))
		for range 40 {
			time.Sleep(150 * time.Millisecond)
			next := fmt.Sprint(w.snapshot(id))
			if next == last {
				break
			}
			last = next
		}
	}
}

func changed(before, after map[string]string) []string {
	var out []string
	for table, was := range before {
		if after[table] != was {
			out = append(out, fmt.Sprintf("%s:\n  before: %s\n  after:  %s", table, was, after[table]))
		}
	}
	return out
}
