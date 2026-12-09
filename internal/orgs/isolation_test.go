package orgs

// The isolation suite: a release gate. It is generated from the real route table and the
// real MCP tool list, and calls every one as each organisation against the other's data.
// A new route needs a routing rule and a new tool needs a case, or this fails.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/server"
)

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestEveryRouteHasARoutingRule(t *testing.T) {
	cfg, first := startFirst(t, t.TempDir())
	h := handler.New(first, quiet)
	patterns := server.Routes(h, &cfg).Patterns()
	if len(patterns) < 150 {
		t.Fatalf("only %d routes: is the table being recorded?", len(patterns))
	}
	for _, p := range patterns {
		if _, ok := routeRules[p]; !ok {
			t.Errorf("route %q has no routing rule in internal/orgs/router.go: say how it finds its organisation", p)
		}
	}
	for p := range routeRules {
		if !slices.Contains(patterns, p) {
			t.Errorf("routing rule for %q, which is not a route", p)
		}
	}
}

// "{$}" is matched too, so that "/" and "/privacy/" are requested as themselves.
var pathParam = regexp.MustCompile(`\{([A-Za-z]+|\$)\}`)

// fill puts the victim's identifiers into a route pattern.
func fill(t *testing.T, pattern string, v *tenant) string {
	t.Helper()
	has := func(s string) bool { return strings.Contains(pattern, s) }
	path := pathParam.ReplaceAllStringFunc(pattern, func(m string) string {
		switch m {
		case "{$}":
			return ""
		case "{slug}":
			if has("/team/") {
				return v.teamSlug
			}
			return v.slug
		case "{handle}":
			return v.handle
		case "{userID}", "{userId}":
			return v.userID
		case "{groupId}":
			return v.group
		case "{key}":
			return "telegram"
		case "{room}", "{bookingId}":
			return v.bookingID
		case "{token}":
			switch {
			case has("/invites/"):
				return v.inviteToken
			case has("/manage/"):
				return v.manageToken
			case has("/i/"), has("/links/"):
				return v.linkToken
			case has("/approve/"):
				return v.approvalToken
			}
		case "{id}":
			switch {
			case has("/questions/"):
				return v.questionID
			case has("/users/"):
				return v.userID
			case has("/invites/"):
				return v.inviteID
			case has("/teams/"):
				return v.teamID
			case has("/bookings/"):
				return v.bookingID
			case has("/availability-rules/"):
				return v.ruleID
			case has("/availability-overrides/"):
				return v.overrideID
			case has("/webhooks/"):
				return v.webhookID
			case has("/calendar/connections/"):
				return v.connectionID
			case has("/recordings/"):
				return v.recordingID
			case has("/personal-links/"):
				return v.linkID
			case has("/api-keys/"):
				return v.apiKeyID
			case has("/oauth/connections/"):
				return v.grantID
			}
		}
		t.Fatalf("route %q: the isolation suite does not know what %s is; teach fill()", pattern, m)
		return m
	})
	return path
}

// hostile is a body naming the victim's things in every field a handler reads.
func hostile(v *tenant) map[string]any {
	return map[string]any{
		"user_id": v.userID, "host_id": v.userID, "new_owner_id": v.userID, "to_user_id": v.userID,
		"slug": v.slug, "handle": v.handle, "event_type_slug": v.slug, "event_type_id": v.slug,
		"team_id": v.teamID, "name": "intruder", "label": "intruder", "type": "text",
		"email": v.email, "password": "wrong-password-123", "new_password": "another-password-123",
		"start_at": "2031-03-03T10:00:00Z", "start_time": "10:00", "end_time": "11:00", "day_of_week": 1,
		"date": "2031-03-03", "duration_minutes": 30, "state": "off", "is_admin": true, "role": "member",
		"url": "https://example.org/hook", "events": []string{"booking.created"}, "reason": "intruder",
		"hosts": []map[string]any{{"user_id": v.userID, "role": "required"}},
		"t":     v.roomToken, "token": v.inviteToken,
	}
}

func TestIsolationOfRoutes(t *testing.T) {
	for _, pair := range [][2]int64{{1, 2}, {2, 1}} {
		w := newWorld(t)
		attacker, victim := w.tenants[pair[0]], w.tenants[pair[1]]
		t.Run(attacker.tag+" against "+victim.tag, func(t *testing.T) {
			w.t = t
			for _, pattern := range w.org(1).routes.Patterns() {
				method, path, ok := strings.Cut(pattern, " ")
				if !ok {
					method, path = "GET", pattern
				}
				target := fill(t, path, victim)
				switch {
				case strings.HasSuffix(path, "/calendar/callback"), strings.HasSuffix(path, "/zoom/callback"):
					target += "?state=forged&code=x"
				case path == "/oauth/authorize":
					target += "?response_type=code&client_id=" + victim.tag + "-client&redirect_uri=https://client.example/cb&code_challenge=abc&code_challenge_method=S256"
				}
				var body any
				if method != "GET" && method != "DELETE" && method != "OPTIONS" {
					body = hostile(victim)
				}
				rule := routeRules[pattern]
				private := rule.private
				for _, by := range []string{"session", "key"} {
					session, key := w.signIn(attacker)
					headers := asSession(session)
					if by == "key" {
						headers = asKey(key)
					}
					mine, theirs := w.snapshot(attacker.id), w.snapshot(victim.id, "oauth_clients")
					rec := w.do(method, target, body, headers)
					got := rec.Body.String() + strings.Join(rec.Header().Values("Location"), " ")
					where := pattern + " (" + by + ")"
					if rec.Code == http.StatusTooManyRequests {
						t.Fatalf("%s: rate limited, so nothing was tested", where)
					}
					public := !private && len(rule.sources)+boolInt(rule.serve != nil) > 0
					if public {
						// Anyone holding the victim's address may reach the victim.
						// Nothing of the caller's own organisation may come along.
						if strings.Contains(got, attacker.secret) {
							t.Errorf("%s: shows %s data on a %s address", where, attacker.tag, victim.tag)
						}
						if diff := changed(mine, w.snapshot(attacker.id)); len(diff) > 0 && !writesOwn(pattern) {
							t.Errorf("%s: a %s address changed %s: %s", where, victim.tag, attacker.tag, strings.Join(diff, "\n"))
						}
						continue
					}
					if strings.Contains(got, victim.secret) {
						t.Errorf("%s: %d leaks %s data: %.400s", where, rec.Code, victim.tag, got)
					}
					if diff := changed(theirs, w.snapshot(victim.id, "oauth_clients")); len(diff) > 0 {
						t.Errorf("%s: %d changed %s: %s", where, rec.Code, victim.tag, strings.Join(diff, "\n"))
					}
				}
			}
		})
	}
}

// writesOwn lists public routes that legitimately write to the caller's organisation:
// the consent screen is served to whoever is signed in.
func writesOwn(pattern string) bool { return strings.HasSuffix(pattern, " /oauth/authorize") }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestPublicAddressesReachTheirOwner is the other half: the suite above would pass if
// nothing could reach organisation 2 at all.
func TestPublicAddressesReachTheirOwner(t *testing.T) {
	w := newWorld(t)
	for _, v := range w.tenants {
		other := w.tenants[3-v.id]
		for _, c := range []struct{ path, want string }{
			{"/book/" + v.slug, v.secret + " meeting"},
			{"/v1/event-types/" + v.slug + "/public", v.secret + " meeting"},
			{"/v1/event-types/" + v.slug + "/questions", v.secret + " question"},
			{"/u/" + v.handle, v.secret},
			{"/team/" + v.teamSlug, v.secret},
			{"/manage/" + v.manageToken, v.secret},
			{"/i/" + v.linkToken, v.secret},
			{"/i/" + v.linkToken + "/t/" + v.slug, v.secret + " meeting"},
			{"/v1/invites/" + v.inviteToken, "invitee-" + v.tag},
			{"/v1/bookings/" + v.bookingID, v.bookingID},
		} {
			// As a stranger, and as someone signed in to the other organisation.
			session, _ := w.signIn(other)
			for _, headers := range []map[string]string{nil, asSession(session)} {
				rec := w.do("GET", c.path, nil, headers)
				if rec.Code != 200 || !strings.Contains(rec.Body.String(), c.want) {
					t.Errorf("GET %s: %d, want %q: %.300s", c.path, rec.Code, c.want, rec.Body)
				}
				if strings.Contains(rec.Body.String(), other.secret) {
					t.Errorf("GET %s shows %s data", c.path, other.tag)
				}
			}
		}
		// Signed in, each sees their own lists.
		for _, path := range []string{"/v1/event-types", "/v1/bookings", "/v1/webhooks", "/v1/teams", "/v1/personal-links"} {
			session, key := w.signIn(v)
			for _, headers := range []map[string]string{asSession(session), asKey(key)} {
				rec := w.do("GET", path, nil, headers)
				if rec.Code != 200 || !strings.Contains(rec.Body.String(), v.secret) || strings.Contains(rec.Body.String(), other.secret) {
					t.Errorf("%s: GET %s: %d %.300s", v.tag, path, rec.Code, rec.Body)
				}
			}
		}
		// Signing in by email lands in the right organisation.
		rec := w.do("POST", "/v1/auth/login/email", map[string]any{"email": v.email, "password": v.password}, nil)
		if rec.Code != 200 || len(rec.Result().Cookies()) == 0 {
			t.Fatalf("%s: sign in: %d %s", v.tag, rec.Code, rec.Body)
		}
		me := w.do("GET", "/v1/users/me", nil, asSession(rec.Result().Cookies()[0].Value))
		if !strings.Contains(me.Body.String(), v.email) {
			t.Errorf("%s: signed in as %s", v.tag, me.Body)
		}
	}
}

// toolCases gives, for every MCP tool, arguments aimed at the victim.
func toolCases(v *tenant) map[string]map[string]any {
	span := []map[string]any{{"start": "2031-03-03T10:00:00Z", "end": "2031-03-03T10:30:00Z"}}
	window := []map[string]any{{"date": "2031-03-03", "start": "10:00", "end": "11:00"}}
	return map[string]map[string]any{
		"list_event_types":          {},
		"bookmeet_help":             {},
		"get_event_type":            {"event_type_id": v.slug},
		"get_available_slots":       {"event_type_id": v.slug},
		"get_booking":               {"booking_id": v.bookingID},
		"list_bookings":             {"host_id": v.userID},
		"create_booking":            {"event_type_id": v.slug, "start_at": "2031-03-03T10:00:00Z", "name": "intruder", "email": "x@example.com", "timezone": "UTC"},
		"reschedule_booking":        {"booking_id": v.bookingID, "new_start_at": "2031-03-03T11:00:00Z"},
		"cancel_booking":            {"booking_id": v.bookingID},
		"get_meeting_notes":         {"booking_id": v.bookingID},
		"get_transcript":            {"booking_id": v.bookingID},
		"book_for_guest":            {"event_type": v.slug, "start_at": "2031-03-03T10:00:00Z", "guest_name": "intruder", "guest_email": "x@example.com"},
		"check_personal_link_offer": {"event_type": v.slug, "guest_name": "intruder", "windows": window},
		"create_personal_link":      {"event_type": v.slug, "guest_name": "intruder", "windows": window, "replaces_link_id": v.linkID},
		"list_personal_links":       {},
		"get_personal_link":         {"link_id": v.linkID},
		"cancel_personal_link":      {"link_id": v.linkID},
		"owner_approve":             {"ticket": "forged", "key": "forged"},
		"show_my_calendar":          {"event_type": v.slug, "spans": span},
		"card_meeting_types":        {},
		"show_calendar":             {"date": "2031-03-03", "days": 2, "event_type": v.slug},
	}
}

func TestIsolationOfMCPTools(t *testing.T) {
	w := newWorld(t)
	for _, pair := range [][2]int64{{1, 2}, {2, 1}} {
		attacker, victim := w.tenants[pair[0]], w.tenants[pair[1]]
		_, out, body := w.rpc(attacker.apiKey, "tools/list", map[string]any{})
		result, _ := out["result"].(map[string]any)
		list, _ := result["tools"].([]any)
		if len(list) < 15 {
			t.Fatalf("tools/list: %s", body)
		}
		cases := toolCases(victim)
		for _, item := range list {
			name, _ := item.(map[string]any)["name"].(string)
			args, ok := cases[name]
			if !ok {
				t.Errorf("MCP tool %q has no isolation case: add one to toolCases", name)
				continue
			}
			theirs := w.snapshot(victim.id)
			res := w.tool(attacker.apiKey, name, args)
			if strings.Contains(res.text, victim.secret) {
				t.Errorf("%s as %s leaks %s data: %.400s", name, attacker.tag, victim.tag, res.text)
			}
			w.settle()
			if diff := changed(theirs, w.snapshot(victim.id)); len(diff) > 0 {
				t.Errorf("%s as %s changed %s: %s", name, attacker.tag, victim.tag, strings.Join(diff, "\n"))
			}
		}
	}
	// And each reaches their own through the same door.
	for _, v := range w.tenants {
		res := w.tool(v.apiKey, "get_event_type", map[string]any{"event_type_id": v.slug})
		if res.isError || !strings.Contains(res.text, v.secret) {
			t.Errorf("%s: own meeting type over MCP: %s", v.tag, res.text)
		}
	}
}
