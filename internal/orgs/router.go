package orgs

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/handler"
)

// maxPeek bounds how much of a body is read to find the organisation. Every body routed
// on is far smaller; the handler applies its own limit to the whole.
const maxPeek = 64 << 10

// source is one place in a request that can say which organisation it is for. It returns 0
// when it cannot tell.
type source func(m *Manager, r *http.Request) int64

// rule says how a route finds its organisation: the first source that answers wins. A rule
// with no sources is served by organisation 1.
//
// Routing is not authorisation. A source only picks the database; the organisation's own
// handler then authenticates the request against that database alone.
type rule struct {
	private bool // served to whoever the session or key belongs to
	sources []source
	// serve, when set, replaces the usual "pick one and serve".
	serve func(m *Manager, w http.ResponseWriter, r *http.Request)
}

func from(s ...source) rule { return rule{sources: s} }

var (
	firstOrg = rule{}
	// signedIn is every route behind a session or an API key. The key comes first, as
	// RequireAuth reads it first.
	signedIn = rule{private: true, sources: []source{apiToken, session}}
)

// routeRules is the route table: every registered pattern has exactly one entry, and a test
// fails the build when a route is added without one.
var routeRules = map[string]rule{}

func add(r rule, patterns ...string) {
	for _, p := range patterns {
		routeRules[p] = r
	}
}

func init() {
	// The same for everyone, or part of a fresh install.
	add(firstOrg,
		"GET /healthz", "GET /readyz", "GET /version",
		"POST /v1/setup", "POST /v1/auth/claim",
		"GET /.well-known/oauth-protected-resource", "GET /.well-known/oauth-authorization-server",
		"POST /oauth/register",
		"GET /embed.js", "GET /booking.css",
		"GET /assets/livekit-client.js", "GET /assets/livekit-room.js",
		"GET /favicon.svg", "GET /favicon.ico", "GET /admin", "/admin/",
		// BookMeet's own pages: public, and they read no organisation's data.
		"GET /{$}", "GET /privacy", "GET /terms", "GET /privacy/{$}", "GET /terms/{$}",
		"GET /branding/bookmeet-email-header.png", "GET /branding/bookmeet-share.png", "GET /branding/bookmeet-mark.png",
		"OPTIONS /v1/bookings", "OPTIONS /v1/event-types/{slug}/assistant",
	)

	// Behind a session or an API key.
	add(signedIn,
		"GET /v1/auth/status", "POST /v1/auth/logout", "POST /v1/auth/sessions/revoke-all",
		"GET /v1/auth/login", "GET /v1/auth/callback",
		"GET /v1/auth/microsoft/login", "GET /v1/auth/microsoft/callback",
		"POST /v1/users/me/password", "POST /v1/users/{id}/password",
		"POST /v1/invites", "GET /v1/invites", "DELETE /v1/invites/{id}", "POST /v1/invites/{id}/resend",
		"GET /v1/users", "DELETE /v1/users/{id}", "PATCH /v1/users/{id}/role",
		"POST /v1/users/{id}/transfer-ownership", "POST /v1/users/{id}/archive",
		"POST /v1/users/{id}/restore", "GET /v1/users/{id}/upcoming-bookings",
		"POST /v1/users/{id}/upcoming-bookings/{bookingId}/cancel",
		"POST /v1/teams", "GET /v1/teams", "GET /v1/teams/{id}", "PATCH /v1/teams/{id}", "DELETE /v1/teams/{id}",
		"POST /v1/teams/{id}/members", "PATCH /v1/teams/{id}/members/{userId}", "DELETE /v1/teams/{id}/members/{userId}",
		"GET /v1/users/me", "PATCH /v1/users/me", "POST /v1/users/me/avatar", "DELETE /v1/users/me/avatar",
		"GET /v1/settings/email", "PATCH /v1/settings/email", "POST /v1/settings/email/test", "POST /v1/settings/email/rsvp-webhook",
		"GET /v1/settings/google", "PATCH /v1/settings/google",
		"GET /v1/settings/zoom", "PATCH /v1/settings/zoom",
		"GET /v1/settings/livekit", "PATCH /v1/settings/livekit",
		"GET /v1/settings/storage", "PATCH /v1/settings/storage",
		"GET /v1/settings/notetaker", "PATCH /v1/settings/notetaker",
		"GET /v1/bookings/{id}/notes", "POST /v1/bookings/{id}/notes/regenerate", "GET /v1/bookings/{id}/transcript",
		"GET /v1/settings/stripe", "PATCH /v1/settings/stripe",
		"GET /v1/settings/tracking", "PATCH /v1/settings/tracking",
		"GET /v1/settings/llm", "PATCH /v1/settings/llm", "POST /v1/settings/llm/test",
		"GET /v1/feature-flags", "PUT /v1/feature-flags/{key}",
		"GET /v1/billing", "POST /v1/billing/checkout", "POST /v1/billing/confirm", "POST /v1/billing/portal",
		"GET /v1/settings/assistant", "PATCH /v1/settings/assistant",
		"POST /v1/settings/assistant/telegram/link", "DELETE /v1/settings/assistant/telegram/link",
		"GET /v1/personal-links", "GET /v1/personal-links/{id}/url", "DELETE /v1/personal-links/{id}",
		"PUT /v1/personal-links/view",
		"POST /v1/personal-links/chat", "POST /v1/personal-links/chat/tool", "GET /v1/personal-links/chat/card",
		"GET /v1/settings/branding", "PATCH /v1/settings/branding", "GET /v1/settings/branding/preview",
		"POST /v1/settings/branding/logo", "DELETE /v1/settings/branding/logo",
		"POST /v1/settings/branding/banner", "DELETE /v1/settings/branding/banner",
		"POST /v1/event-types", "GET /v1/event-types", "GET /v1/event-types/{slug}",
		"PATCH /v1/event-types/{slug}", "DELETE /v1/event-types/{slug}",
		"POST /v1/event-types/{slug}/duplicate", "POST /v1/event-types/{slug}/transfer",
		"GET /v1/event-types/{slug}/hosts", "PUT /v1/event-types/{slug}/hosts",
		"POST /v1/event-types/{slug}/test-email",
		"POST /v1/availability-rules", "GET /v1/availability-rules",
		"PATCH /v1/availability-rules/{id}", "DELETE /v1/availability-rules/{id}",
		"POST /v1/availability-overrides", "GET /v1/availability-overrides",
		"PATCH /v1/availability-overrides/{id}", "DELETE /v1/availability-overrides/{id}",
		"DELETE /v1/availability-overrides/group/{groupId}",
		"GET /v1/event-types/{slug}/questions/admin", "POST /v1/event-types/{slug}/questions",
		"PATCH /v1/event-types/{slug}/questions/{id}", "DELETE /v1/event-types/{slug}/questions/{id}",
		"GET /v1/bookings", "PUT /v1/bookings/view", "POST /v1/bookings/{id}/cancel", "PATCH /v1/bookings/{id}/reschedule",
		"POST /v1/bookings/{id}/reassign", "GET /v1/bookings/{id}/answers",
		"GET /v1/recordings", "DELETE /v1/recordings", "GET /v1/recordings/{id}/consent",
		"GET /v1/recordings/{id}/download", "DELETE /v1/recordings/{id}",
		"POST /v1/webhooks", "GET /v1/webhooks", "PATCH /v1/webhooks/{id}", "DELETE /v1/webhooks/{id}",
		"GET /v1/webhooks/{id}/deliveries",
		"GET /v1/gmail/status", "GET /v1/gmail/connect", "DELETE /v1/gmail/connection",
		"GET /v1/calendar/connect", "POST /v1/calendar/caldav/connect", "GET /v1/calendar/status",
		"POST /v1/calendar/connections/{id}/destination", "GET /v1/calendar/connections/{id}/calendars",
		"PUT /v1/calendar/connections/{id}/calendars", "DELETE /v1/calendar/connections/{id}", "DELETE /v1/calendar",
		"GET /v1/zoom/connect", "GET /v1/zoom/status", "DELETE /v1/zoom",
		"GET /v1/api-keys", "POST /v1/api-keys", "DELETE /v1/api-keys/{id}",
		"GET /v1/oauth/connections", "DELETE /v1/oauth/connections/{id}",
	)

	// Signing in, before there is a session.
	add(rule{serve: byEmail}, "POST /v1/auth/login/email", "POST /v1/auth/magic-link/request", "POST /v1/auth/password/forgot")
	add(from(query("token", handler.CredMagicLink)), "GET /v1/auth/magic-link/verify")
	add(from(body("token", handler.CredPasswordReset)), "POST /v1/auth/password/reset")
	add(from(path("token", handler.CredInvite)), "GET /v1/invites/{token}", "POST /v1/invites/{token}/claim")

	// Connecting an AI app.
	add(from(apiToken), "/mcp")
	add(rule{serve: authorize}, "GET /oauth/authorize", "POST /oauth/authorize")
	add(from(form("code", handler.CredOAuthCode), form("refresh_token", handler.CredOAuthRefresh)), "POST /oauth/token")

	// Public pages and the booking widget: the address names the organisation.
	add(from(pathName("slug", handler.NameEventType)),
		"GET /book/{slug}", "GET /v1/event-types/{slug}/public", "POST /v1/event-types/{slug}/places",
		"GET /v1/event-types/{slug}/slots", "POST /v1/event-types/{slug}/assistant",
		"GET /v1/event-types/{slug}/questions")
	add(from(pathName("handle", handler.NamePerson)), "GET /u/{handle}")
	add(from(pathName("slug", handler.NameTeam)), "GET /team/{slug}")
	add(from(bodyName("event_type_slug", handler.NameEventType)), "POST /v1/bookings")
	add(from(path("id", handler.CredBookingID), apiToken, session), "GET /v1/bookings/{id}")
	add(from(path("userID", handler.CredUserID)), "GET /avatars/{userID}")
	add(from(orgQuery), "GET /branding/logo", "GET /branding/banner")

	// Links sent to people.
	add(from(path("token", handler.CredManage)),
		"GET /manage/{token}", "POST /manage/{token}/reschedule", "POST /manage/{token}/cancel")
	add(from(path("token", handler.CredPersonalLink)),
		"GET /i/{token}", "GET /i/{token}/t/{slug}", "GET /i/{token}/t/{slug}/slots", "POST /i/{token}/book",
		"GET /i/{token}/k/{key}", "GET /i/{token}/k/{key}/slots")
	add(from(path("token", handler.CredApproval)), "GET /approve/{token}", "POST /approve/{token}")

	// The video room.
	add(from(query("t", handler.CredRoomToken)), "GET /room/{room}")
	add(from(body("t", handler.CredRoomToken)),
		"POST /v1/livekit/token", "POST /v1/livekit/room/end", "POST /v1/livekit/room/reassign-host",
		"POST /v1/livekit/room/screenshare", "POST /v1/livekit/record/start", "POST /v1/livekit/record/stop",
		"POST /v1/livekit/consent")

	// Other services calling in.
	add(from(liveKitSignature), "POST /v1/livekit/webhook", "POST /v1/livekit/egress-webhook")
	add(from(orgQuery), "POST /v1/stripe/webhook", "POST /v1/email/inbound/resend")
	add(from(header("X-Telegram-Bot-Api-Secret-Token", handler.CredTelegram)), "POST /v1/telegram/webhook")
	add(from(query("state", handler.CredCalendarState), session), "GET /v1/calendar/callback")
	add(from(query("state", handler.CredZoomState), session), "GET /v1/zoom/callback")
	// Zoom's removal notice: the first organisation verifies the signature (the Secret Token
	// is the service's own) and removes the Zoom user's connections in every organisation.
	add(firstOrg, "POST /v1/zoom/deauthorized")
}

// newRouter matches a request against the real route table and hands it to the chosen
// organisation's own routes. With one organisation there is nothing to choose.
func (m *Manager) newRouter(cfg *config.Config) http.Handler {
	table := m.get(DefaultOrg).routes
	mux := http.NewServeMux()
	for _, pattern := range table.Patterns() {
		r, ok := routeRules[pattern]
		if !ok {
			// A test holds this to zero. At run time it is organisation 1's, as before.
			m.logger.Error("organisations: route without a routing rule", "pattern", pattern)
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, req *http.Request) {
			if len(m.loaded()) == 1 {
				table.ServeHTTP(w, req)
				return
			}
			if r.serve != nil {
				r.serve(m, w, req)
				return
			}
			m.serve(m.pick(r, req), w, req)
		})
	}
	// The manager's own public routes (ownRoutes): an invitation's page and the address a
	// "Sign in as" opens. Nothing of the console is served on this listener.
	own := m.ownRoutes()
	for _, pattern := range own.Patterns() {
		mux.Handle(pattern, own)
	}
	// Anything else gets organisation 1's own 404 or 405.
	mux.HandleFunc("/", table.ServeHTTP)
	return mux
}

func (m *Manager) pick(r rule, req *http.Request) int64 {
	for _, s := range r.sources {
		if id := s(m, req); id != 0 {
			return id
		}
	}
	return DefaultOrg
}

func (m *Manager) serve(id int64, w http.ResponseWriter, r *http.Request) {
	o := m.get(id)
	if o == nil {
		// Never fall back to another organisation's data for one that is not loaded.
		http.Error(w, "this account is not available right now", http.StatusServiceUnavailable)
		return
	}
	o.routes.ServeHTTP(w, r)
}

// owner returns the organisation that issued the value, or 0.
func (m *Manager) owner(r *http.Request, kind handler.Credential, value string) int64 {
	if value == "" {
		return 0
	}
	for _, o := range m.loaded() {
		if o.handler.Owns(r.Context(), kind, value) {
			return o.id
		}
	}
	return 0
}

// holder returns the organisation a public name is registered to, or 0.
func (m *Manager) holder(r *http.Request, kind, name string) int64 {
	var id int64
	if name == "" || m.central.QueryRowContext(r.Context(),
		`SELECT org_id FROM public_names WHERE kind = ? AND name = ?`, kind, name).Scan(&id) != nil {
		return 0
	}
	return id
}

func session(m *Manager, r *http.Request) int64 {
	c, err := r.Cookie(handler.SessionCookieName)
	if err != nil {
		return 0
	}
	return m.owner(r, handler.CredSession, c.Value)
}

func apiToken(m *Manager, r *http.Request) int64 {
	token := r.Header.Get("X-API-Key")
	if token == "" {
		scheme, rest, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if ok && strings.EqualFold(scheme, "Bearer") {
			token = strings.TrimSpace(rest)
		}
	}
	return m.owner(r, handler.CredAPIToken, token)
}

func path(name string, kind handler.Credential) source {
	return func(m *Manager, r *http.Request) int64 { return m.owner(r, kind, r.PathValue(name)) }
}

func query(name string, kind handler.Credential) source {
	return func(m *Manager, r *http.Request) int64 { return m.owner(r, kind, r.URL.Query().Get(name)) }
}

func header(name string, kind handler.Credential) source {
	return func(m *Manager, r *http.Request) int64 { return m.owner(r, kind, r.Header.Get(name)) }
}

func pathName(name, kind string) source {
	return func(m *Manager, r *http.Request) int64 { return m.holder(r, kind, r.PathValue(name)) }
}

func body(field string, kind handler.Credential) source {
	return func(m *Manager, r *http.Request) int64 { return m.owner(r, kind, jsonField(r, field)) }
}

func bodyName(field, kind string) source {
	return func(m *Manager, r *http.Request) int64 { return m.holder(r, kind, jsonField(r, field)) }
}

func form(field string, kind handler.Credential) source {
	return func(m *Manager, r *http.Request) int64 {
		v, err := url.ParseQuery(string(peek(r)))
		if err != nil {
			return 0
		}
		return m.owner(r, kind, v.Get(field))
	}
}

func orgQuery(_ *Manager, r *http.Request) int64 {
	id, err := strconv.ParseInt(r.URL.Query().Get("o"), 10, 64)
	if err != nil || id < 1 {
		return 0
	}
	return id
}

func liveKitSignature(m *Manager, r *http.Request) int64 {
	b := peek(r)
	for _, o := range m.loaded() {
		if o.handler.OwnsLiveKitWebhook(r.Header.Get("Authorization"), b) {
			return o.id
		}
	}
	return 0
}

// peek reads the start of the body and puts it back.
func peek(r *http.Request) []byte {
	if r.Body == nil {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, maxPeek))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(b), r.Body), r.Body}
	return b
}

// jsonField reads one top-level string from a JSON body. It decodes into a struct-like
// map with encoding/json, matching names the way the handlers do: without regard to case,
// the last one winning.
func jsonField(r *http.Request, field string) string {
	dec := json.NewDecoder(bytes.NewReader(peek(r)))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	var out string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return ""
		}
		var v any
		if err := dec.Decode(&v); err != nil {
			return ""
		}
		if name, ok := k.(string); ok && strings.EqualFold(name, field) {
			if s, ok := v.(string); ok {
				out = s
			}
		}
	}
	return out
}

// byEmail serves sign-in by email address, which may belong to people in several
// organisations. Each that knows the address is tried, oldest first, until one accepts.
// The answers to "send me a link" are the same whether or not the address is known, so
// every organisation that knows it sends one.
func byEmail(m *Manager, w http.ResponseWriter, r *http.Request) {
	body := peek(r)
	email := jsonField(r, "email")
	var found []int64
	for _, o := range m.loaded() {
		if o.handler.Owns(r.Context(), handler.CredEmail, email) {
			found = append(found, o.id)
		}
	}
	if len(found) <= 1 {
		id := DefaultOrg
		if len(found) == 1 {
			id = found[0]
		}
		m.serve(id, w, r)
		return
	}
	signingIn := r.URL.Path == "/v1/auth/login/email"
	var answer *recorder
	for _, id := range found {
		o := m.get(id)
		if o == nil {
			continue
		}
		again := r.Clone(r.Context())
		again.Body = io.NopCloser(bytes.NewReader(body))
		rec := &recorder{header: w.Header().Clone(), status: http.StatusOK}
		o.routes.ServeHTTP(rec, again)
		if answer == nil || signingIn {
			answer = rec
		}
		if signingIn && rec.status < 300 {
			break
		}
	}
	if answer == nil {
		m.serve(DefaultOrg, w, r)
		return
	}
	for k, v := range answer.header {
		w.Header()[k] = v
	}
	w.WriteHeader(answer.status)
	_, _ = w.Write(answer.body.Bytes()) // #nosec G705 -- a handler's own response, passed through
}

type recorder struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) WriteHeader(code int)        { r.status = code }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }

// authorize serves the consent screen in the signed-in person's organisation. A connector
// registers before anyone signs in, which lands in organisation 1, so its registration is
// copied over first.
func authorize(m *Manager, w http.ResponseWriter, r *http.Request) {
	id := m.pick(signedIn, r)
	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		if v, err := url.ParseQuery(string(peek(r))); err == nil {
			clientID = v.Get("client_id")
		}
	}
	if o := m.get(id); o != nil && id != DefaultOrg && clientID != "" {
		if c, ok := m.get(DefaultOrg).handler.FindOAuthClient(r.Context(), clientID); ok {
			if err := o.handler.AddOAuthClient(r.Context(), c); err != nil {
				m.logger.Error("organisations: copy connector registration", "organisation", id, "error", err)
			}
		}
	}
	m.serve(id, w, r)
}
