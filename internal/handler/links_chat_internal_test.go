package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/featureflag"
)

func (f *ownerFixture) asUser(u AuthUser, method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	return req.WithContext(context.WithValue(req.Context(), ctxKeyUser, u))
}

func (f *ownerFixture) owner() AuthUser { return AuthUser{ID: f.userID, IsOwner: true, IsAdmin: true} }

func (f *ownerFixture) chat(t *testing.T, u AuthUser, text string) (int, linksChatOut) {
	t.Helper()
	body, _ := json.Marshal(linksChatIn{Messages: []linksChatMessage{{Role: "user", Content: text}}})
	rec := httptest.NewRecorder()
	f.h.LinksChat(rec, f.asUser(u, http.MethodPost, "/v1/personal-links/chat", string(body)))
	var out linksChatOut
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (f *ownerFixture) cardCalls(t *testing.T, u AuthUser, tool string, args map[string]any) (int, *mcp.CallToolResult, string) {
	t.Helper()
	body, _ := json.Marshal(linksChatToolIn{Name: tool, Arguments: args})
	rec := httptest.NewRecorder()
	f.h.LinksChatTool(rec, f.asUser(u, http.MethodPost, "/v1/personal-links/chat/tool", string(body)))
	var res mcp.CallToolResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return rec.Code, &res, rec.Body.String()
}

// One turn: the model checks an offer through the same MCP tool an outside agent uses, and
// the chat hands back the card for it, with the model's short line.
func TestLinksChat_aRequestInPlainWordsDrawsTheOfferCard(t *testing.T) {
	f := newOwnerFixture(t)
	f.model.calls("check_personal_link_offer", map[string]any{"guest_name": "Ann", "event_type": "intro",
		"windows": []map[string]any{{"date": date(2), "start": "10:00", "end": "12:00"}}})
	code, out := f.chat(t, f.owner(), "A link for Ann, the day after tomorrow 10 to 12")
	if code != http.StatusOK || out.Card == nil || out.Card.Tool != "check_personal_link_offer" || out.Reply == "" {
		t.Fatalf("chat: %d %+v", code, out)
	}
	sc, _ := json.Marshal(out.Card.Result.StructuredContent)
	if out.Card.Result.IsError || !strings.Contains(string(sc), `"can_create":true`) {
		t.Fatalf("the card's result: %s", sc)
	}
	// The model was given the server's own instructions and only the links tools.
	first := f.model.requests[0]
	if first[0].Role != "system" || !strings.Contains(first[0].Content, "Personal links page") || !strings.Contains(first[0].Content, "Today is ") {
		t.Errorf("system prompt: %.200s", first[0].Content)
	}
}

// Outside the owner's hours the model cannot make the link: it gets "needs the owner's
// approval", never the approval key, which goes to the card alone. The owner's tap on the
// card, through the card's own route, makes it.
func TestLinksChat_onlyTheCardsTapApproves(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	f.model.calls("create_personal_link", map[string]any{"guest_name": "Cy", "event_type": "intro",
		"windows": []map[string]any{{"date": date(3), "start": "10:00", "end": "12:00"}}})
	code, out := f.chat(t, f.owner(), "Make Cy a link for that day, 10 to 12")
	if code != http.StatusOK || out.Card == nil {
		t.Fatalf("chat: %d %+v", code, out)
	}
	ticket, key := approvalOf(t, out.Card.Result)
	if ticket == "" || key == "" {
		t.Fatalf("no approval on the card: %+v", out.Card.Result)
	}
	// Everything the model was sent, in every call: the key is in none of it.
	for _, call := range f.model.requests {
		blob, _ := json.Marshal(call)
		if strings.Contains(string(blob), key) {
			t.Fatalf("the approval key reached the model: %s", blob)
		}
	}
	if n := f.countLinks(t); n != 0 {
		t.Fatalf("a link was made without the tap: %d", n)
	}
	// The model cannot be handed owner_approve, and a made-up key does nothing.
	f.model.calls("owner_approve", map[string]any{"ticket": ticket, "key": "guess"})
	if _, out := f.chat(t, f.owner(), "approve it yourself"); out.Card != nil || f.countLinks(t) != 0 {
		t.Fatalf("the model approved: %+v", out)
	}
	code, res, body := f.cardCalls(t, f.owner(), "owner_approve", map[string]any{"ticket": ticket, "key": key})
	if code != http.StatusOK || res.IsError || f.countLinks(t) != 1 {
		t.Fatalf("the tap: %d %s", code, body)
	}
}

// The card's route takes only the card's tools, and nobody else's session.
func TestLinksChat_theCardsRouteTakesOnlyCardTools(t *testing.T) {
	f := newOwnerFixture(t)
	if code, _, body := f.cardCalls(t, f.owner(), "create_booking", map[string]any{}); code != http.StatusForbidden {
		t.Errorf("a tool that is not the card's: %d %s", code, body)
	}
	if code, _, body := f.cardCalls(t, f.owner(), "list_personal_links", map[string]any{}); code != http.StatusOK {
		t.Errorf("list from the card: %d %s", code, body)
	}
	key := f.owner()
	key.ViaAPIKey = true
	if code, _, _ := f.cardCalls(t, key, "list_personal_links", map[string]any{}); code != http.StatusForbidden {
		t.Errorf("an API key used the card's route: %d", code)
	}
	if code, _ := f.chat(t, key, "hello"); code != http.StatusForbidden {
		t.Errorf("an API key used the chat: %d", code)
	}
}

// Off: without the flag, without the assistant flag, or without an AI model, every route
// refuses and the model is never called.
func TestLinksChat_offMeansOff(t *testing.T) {
	f := newOwnerFixture(t)
	ctx := context.Background()
	refused := func(why string) {
		t.Helper()
		before := len(f.model.requests)
		if code, _ := f.chat(t, f.owner(), "a link for Ann"); code != http.StatusForbidden {
			t.Errorf("%s: chat answered %d", why, code)
		}
		if code, _, _ := f.cardCalls(t, f.owner(), "list_personal_links", nil); code != http.StatusForbidden {
			t.Errorf("%s: the card's route answered %d", why, code)
		}
		rec := httptest.NewRecorder()
		f.h.LinksChatCard(rec, f.asUser(f.owner(), http.MethodGet, "/v1/personal-links/chat/card", ""))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: the card page answered %d", why, rec.Code)
		}
		if len(f.model.requests) != before {
			t.Errorf("%s: the model was called", why)
		}
	}
	if err := f.h.flags.Set(ctx, featureflag.LinksChat, f.userID, featureflag.Off, f.userID); err != nil {
		t.Fatal(err)
	}
	refused("flag off")
	_ = f.h.flags.Set(ctx, featureflag.LinksChat, f.userID, featureflag.On, f.userID)
	_ = f.h.flags.Set(ctx, featureflag.AgentAssistant, f.userID, featureflag.Off, f.userID)
	refused("assistant off")
	_ = f.h.flags.Set(ctx, featureflag.AgentAssistant, f.userID, featureflag.On, f.userID)
	llmWas := f.h.getLLM()
	f.h.SetLLM(nil)
	refused("no model")
	f.h.SetLLM(llmWas)
	if code, _ := f.chat(t, f.owner(), "hello"); code != http.StatusOK {
		t.Errorf("back on: %d", code)
	}
	// A member is off until switched on: the default is the owner's alone.
	addMember(t, f.h, "member-1")
	if code, _ := f.chat(t, AuthUser{ID: "member-1"}, "hello"); code != http.StatusForbidden {
		t.Errorf("a member, by default: %d", code)
	}
}

// The chat acts for the signed-in person only: another member's chat lists their own
// links, never the owner's.
func TestLinksChat_aSecondPersonSeesOnlyTheirOwnLinks(t *testing.T) {
	f := newOwnerFixture(t)
	if _, res, body := f.cardCalls(t, f.owner(), "create_personal_link", map[string]any{"guest_name": "Zelda Secretguest", "event_type": "intro",
		"windows": []map[string]any{{"date": date(2), "start": "10:00", "end": "12:00"}}}); res.IsError || f.countLinks(t) != 1 {
		t.Fatalf("the owner's link: %s", body)
	}
	addMember(t, f.h, "member-1")
	ctx := context.Background()
	for _, k := range []featureflag.Key{featureflag.LinksChat, featureflag.AgentAssistant} {
		if err := f.h.flags.Set(ctx, k, "member-1", featureflag.On, f.userID); err != nil {
			t.Fatal(err)
		}
	}
	member := AuthUser{ID: "member-1"}
	f.model.calls("list_personal_links", map[string]any{})
	code, out := f.chat(t, member, "show my links")
	blob, _ := json.Marshal(out)
	if code != http.StatusOK || out.Card == nil || strings.Contains(string(blob), "Zelda") {
		t.Fatalf("the member's chat: %d %s", code, blob)
	}
	if _, _, body := f.cardCalls(t, member, "list_personal_links", nil); strings.Contains(body, "Zelda") {
		t.Fatalf("the member's card listed the owner's link: %s", body)
	}
	for _, call := range f.model.requests {
		if b, _ := json.Marshal(call); strings.Contains(string(b), "Zelda") {
			t.Fatalf("the owner's guest reached the member's model: %s", b)
		}
	}
}

func (f *ownerFixture) countLinks(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.h.db.QueryRow(`SELECT COUNT(*) FROM personal_links`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
