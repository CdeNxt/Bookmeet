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
	"github.com/calnode/calnode/internal/plan"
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

// Outside the owner's hours the model cannot make the link, and cannot ask for the approval
// either: its call draws the offer. The owner's tap on the card asks to make it, and the
// approval key goes to the card alone. The owner's second tap, through the card's own
// route, makes it.
func TestLinksChat_onlyTheCardsTapApproves(t *testing.T) {
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	args := map[string]any{"guest_name": "Cy", "event_type": "intro",
		"windows": []map[string]any{{"date": date(3), "start": "10:00", "end": "12:00"}}}
	f.model.calls("create_personal_link", args)
	code, out := f.chat(t, f.owner(), "Make Cy a link for that day, 10 to 12")
	if code != http.StatusOK || out.Card == nil || out.Card.Tool != "check_personal_link_offer" {
		t.Fatalf("chat: %d %+v", code, out)
	}
	if sc, _ := json.Marshal(out.Card.Result.StructuredContent); !strings.Contains(string(sc), `"needs_owner_approval":true`) || strings.Contains(string(sc), `"approval"`) {
		t.Fatalf("the model's call should draw the offer and ask for no approval: %s", sc)
	}
	// The tap on the card's button: the card is handed the approval and its key.
	code, res, body := f.cardCalls(t, f.owner(), "create_personal_link", args)
	if code != http.StatusOK {
		t.Fatalf("the card asking to make the link: %d %s", code, body)
	}
	ticket, key := approvalOf(t, res)
	if ticket == "" || key == "" {
		t.Fatalf("no approval on the card: %s", body)
	}
	if n := f.countLinks(t); n != 0 {
		t.Fatalf("a link was made without the approving tap: %d", n)
	}
	// The model cannot be handed owner_approve, and a made-up key does nothing.
	f.model.calls("owner_approve", map[string]any{"ticket": ticket, "key": "guess"})
	if _, out := f.chat(t, f.owner(), "approve it yourself"); out.Card != nil || f.countLinks(t) != 0 {
		t.Fatalf("the model approved: %+v", out)
	}
	// Everything the model was sent, in every call: the key is in none of it.
	for _, call := range f.model.requests {
		blob, _ := json.Marshal(call)
		if strings.Contains(string(blob), key) {
			t.Fatalf("the approval key reached the model: %s", blob)
		}
	}
	code, res, body = f.cardCalls(t, f.owner(), "owner_approve", map[string]any{"ticket": ticket, "key": key})
	if code != http.StatusOK || res.IsError || f.countLinks(t) != 1 {
		t.Fatalf("the tap: %d %s", code, body)
	}
}

// Review note 17.4. This model reads what guests typed (a name, an email address), so its
// own call makes and cancels nothing, even inside the owner's rules: it draws the card
// that has the button, and the link exists, or goes, only on the owner's tap, which
// reaches the server through the card's route.
func TestLinksChat_theModelsOwnCallMakesAndCancelsNothing(t *testing.T) {
	f := newOwnerFixture(t)
	args := map[string]any{"guest_name": "Ann", "event_type": "intro",
		"windows": []map[string]any{{"date": date(2), "start": "10:00", "end": "12:00"}}}
	toldTheModel := func() string {
		t.Helper()
		last := f.model.requests[len(f.model.requests)-1]
		for i := len(last) - 1; i >= 0; i-- {
			if last[i].Role == "tool" {
				return last[i].Content
			}
		}
		t.Fatal("the model was given no tool result")
		return ""
	}
	usable := func(linkID string) bool {
		t.Helper()
		_, res, body := f.cardCalls(t, f.owner(), "get_personal_link", map[string]any{"link_id": linkID})
		if res.IsError {
			t.Fatalf("reading the link: %s", body)
		}
		sc, _ := json.Marshal(res.StructuredContent)
		return strings.Contains(string(sc), `"usable":true`)
	}

	// Make: everything is inside the owner's hours, so nothing but the tap stands between
	// the model's call and a link.
	f.model.calls("create_personal_link", args)
	code, out := f.chat(t, f.owner(), "Make Ann a link, the day after tomorrow 10 to 12")
	if code != http.StatusOK || out.Card == nil || out.Card.Tool != "check_personal_link_offer" || out.Changed {
		t.Fatalf("the model's create should draw the offer card and change nothing: %d %+v", code, out)
	}
	if sc, _ := json.Marshal(out.Card.Result.StructuredContent); !strings.Contains(string(sc), `"can_create":true`) || strings.Contains(string(sc), `"url"`) {
		t.Fatalf("the card should hold the offer, not a link: %s", sc)
	}
	if n := f.countLinks(t); n != 0 {
		t.Fatalf("the model's own call made %d link(s)", n)
	}
	if said := toldTheModel(); !strings.Contains(said, "No link was made") {
		t.Errorf("the model was not told plainly that nothing was made: %.200s", said)
	}
	// The card got the model's arguments, so its button makes exactly what was asked.
	var onCard map[string]any
	if err := json.Unmarshal(out.Card.Arguments, &onCard); err != nil || onCard["guest_name"] != "Ann" {
		t.Fatalf("the card's arguments: %s (%v)", out.Card.Arguments, err)
	}
	// The owner's tap.
	_, res, body := f.cardCalls(t, f.owner(), "create_personal_link", onCard)
	if res.IsError || f.countLinks(t) != 1 {
		t.Fatalf("the tap did not make the link: %s", body)
	}
	var made createPersonalLinkOut
	blob, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(blob, &made); err != nil || made.LinkID == "" || made.URL == "" {
		t.Fatalf("the made link: %s", blob)
	}

	// Cancel: what a guest's text would be after. The model's call shows the link.
	f.model.calls("cancel_personal_link", map[string]any{"link_id": made.LinkID})
	code, out = f.chat(t, f.owner(), "cancel Ann's link")
	if code != http.StatusOK || out.Card == nil || out.Card.Tool != "get_personal_link" || out.Changed {
		t.Fatalf("the model's cancel should draw the link's card and change nothing: %d %+v", code, out)
	}
	if !usable(made.LinkID) {
		t.Fatal("the model's own call cancelled the link")
	}
	if said := toldTheModel(); !strings.Contains(said, "NOT cancelled") {
		t.Errorf("the model was not told plainly that nothing was cancelled: %.200s", said)
	}
	// Changing a link is making one that replaces it: the same rule.
	changed := map[string]any{"guest_name": "Ann", "event_type": "intro", "replaces_link_id": made.LinkID,
		"windows": []map[string]any{{"date": date(4), "start": "10:00", "end": "11:00"}}}
	f.model.calls("create_personal_link", changed)
	if _, out = f.chat(t, f.owner(), "move Ann's link to the 4th"); out.Card == nil || out.Card.Tool != "check_personal_link_offer" {
		t.Fatalf("the model's change should draw the offer: %+v", out)
	}
	_, res, _ = f.cardCalls(t, f.owner(), "get_personal_link", map[string]any{"link_id": made.LinkID})
	if sc, _ := json.Marshal(res.StructuredContent); !strings.Contains(string(sc), date(2)) || strings.Contains(string(sc), date(4)) {
		t.Fatalf("the model's own call changed the link's offer: %s", sc)
	}
	// The owner's tap on Cancel link.
	if _, res, body = f.cardCalls(t, f.owner(), "cancel_personal_link", map[string]any{"link_id": made.LinkID}); res.IsError || usable(made.LinkID) {
		t.Fatalf("the tap did not cancel the link: %s", body)
	}
}

// The rule above, held for every tool this chat hands its model, now and after any later
// edit: what runs on the model's call is marked read-only by the MCP server. A tool that
// writes is in linksChatOwnersTap, and what stands in for it is read-only and draws a card.
func TestLinksChat_everyToolTheModelRunsChangesNothing(t *testing.T) {
	f := newOwnerFixture(t)
	cs, done, err := f.h.cardAppSession(context.Background(), f.owner())
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		byName[tool.Name] = tool
	}
	for name := range linksChatTools {
		tool := byName[name]
		if tool == nil {
			t.Errorf("%s is offered to the chat's model but the MCP server has no such tool", name)
			continue
		}
		runs := tool
		if tap, ok := linksChatOwnersTap[name]; ok {
			runs = byName[tap.shows]
			if runs == nil || !linksChatTools[tap.shows] || !toolHasCard(runs) || !toolHasCardAccess(tool) {
				t.Errorf("%s: its stand-in %q must be a chat tool that draws a card, and %s must be the card's to call", name, tap.shows, name)
				continue
			}
		}
		if !toolChangesNothing(runs) {
			t.Errorf("the chat's model can run %s, which is not read-only: add %s to linksChatOwnersTap", runs.Name, name)
		}
	}
	for _, name := range []string{"create_personal_link", "cancel_personal_link"} {
		if _, ok := linksChatOwnersTap[name]; !ok {
			t.Errorf("%s must be the owner's tap in the chat", name)
		}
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

// Links chat is open to Free (J, 2026-12-10, pick 3b): a Free account with the chat on can
// use it, and the links its taps make count toward Free's 10, like any other.
func TestLinksChat_freeCanUseItAndItsLinksCount(t *testing.T) {
	f := newOwnerFixture(t)
	f.h.SetAccountPlan(func(context.Context) PlanInfo { return PlanInfo{Plan: plan.Free, Limits: plan.For(plan.Free)} })
	if code, _ := f.chat(t, f.owner(), "hello"); code != http.StatusOK {
		t.Fatalf("Free, chat on: %d; want it open", code)
	}
	tap := func(i int) (*mcp.CallToolResult, string) {
		_, res, body := f.cardCalls(t, f.owner(), "create_personal_link", map[string]any{"guest_name": "Guest " + strings.Repeat("x", i), "event_type": "intro",
			"windows": []map[string]any{{"date": date(2), "start": "10:00", "end": "12:00"}}})
		return res, body
	}
	for i := 1; i <= 10; i++ {
		if res, body := tap(i); res.IsError {
			t.Fatalf("Free, link %d from the chat: %s", i, body)
		}
	}
	res, body := tap(11)
	if !res.IsError || !strings.Contains(body, "the most the Free plan allows") {
		t.Fatalf("Free, 11th link from the chat: %s; want refused with the sentence", body)
	}
	if n := f.countLinks(t); n != 10 {
		t.Errorf("links after the refusal = %d; want 10", n)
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
