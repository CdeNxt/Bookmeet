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

func setFlag(t *testing.T, h *Handler, k featureflag.Key, userID string, st featureflag.State) {
	t.Helper()
	if err := h.flags.Set(context.Background(), k, userID, st, "test"); err != nil {
		t.Fatalf("set %s: %v", k, err)
	}
}

// connectMCPAs connects to the MCP server as one signed-in person, the way /mcp binds them.
func connectMCPAs(t *testing.T, h *Handler, userID string) *mcp.ClientSession {
	t.Helper()
	ctx := withMCPCaller(context.Background(), mcpCaller{UserID: userID})
	srvT, cliT := mcp.NewInMemoryTransports()
	go func() { _ = h.MCPServer().Run(ctx, srvT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(context.Background(), cliT, nil)
	if err != nil {
		t.Fatalf("MCP connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) map[string]bool {
	t.Helper()
	lt, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, tool := range lt.Tools {
		out[tool.Name] = true
	}
	return out
}

func addMember(t *testing.T, h *Handler, id string) {
	t.Helper()
	if _, err := h.db.Exec(`INSERT INTO users (id, email, name, iana_timezone) VALUES (?, ?, 'Friend', 'UTC')`,
		id, id+"@example.com"); err != nil {
		t.Fatal(err)
	}
	h.flags.Invalidate()
}

// Every tool the assistant registers is one the agent_assistant flag switches, and every
// name in the switched list is a tool that exists. A new assistant tool that is not added
// to mcpAssistantToolNames would stay reachable with the assistant switched off.
func TestMCPFlags_everyAssistantToolIsSwitched(t *testing.T) {
	f := newChatFixture(t)
	s := mcp.NewServer(&mcp.Implementation{Name: "assistant-only", Version: "0"}, nil)
	f.h.addAssistantTools(s)
	f.h.addAssistantCreateTools(s)
	f.h.addAssistantBookTools(s)
	f.h.addAssistantAnswerTools(s)
	f.h.addAssistantCards(s)
	srvT, cliT := mcp.NewInMemoryTransports()
	go func() { _ = s.Run(context.Background(), srvT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(context.Background(), cliT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	registered := toolNames(t, cs)
	for name := range registered {
		if !mcpAssistantToolNames[name] {
			t.Errorf("assistant tool %s is not in mcpAssistantToolNames, so its flag does not switch it", name)
		}
	}
	for name := range mcpAssistantToolNames {
		if !registered[name] {
			t.Errorf("mcpAssistantToolNames lists %s, which the assistant does not register", name)
		}
	}
}

func TestMCPFlags_offHidesAndRefusesTheAssistant_onlyForThatPerson(t *testing.T) {
	f := newChatFixture(t)
	addMember(t, f.h, "u-friend")

	// Default: on for everyone.
	if got := toolNames(t, connectMCPAs(t, f.h, "u-friend")); !got["list_personal_links"] || !got["list_event_types"] {
		t.Fatalf("with the default the friend should have the assistant and the booking tools; got %v", got)
	}

	setFlag(t, f.h, featureflag.AgentAssistant, "u-friend", featureflag.Off)
	cs := connectMCPAs(t, f.h, "u-friend")
	got := toolNames(t, cs)
	for name := range mcpAssistantToolNames {
		if got[name] {
			t.Errorf("assistant switched off, but %s is still listed", name)
		}
	}
	for _, core := range []string{"list_event_types", "get_available_slots", "create_booking", "list_bookings"} {
		if !got[core] {
			t.Errorf("booking tool %s must never be switched off by a flag", core)
		}
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_personal_links", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Error("a switched-off assistant tool answered a direct call")
	}

	// The owner is not affected by the friend's switch.
	if got := toolNames(t, connectMCPAs(t, f.h, f.userID)); !got["list_personal_links"] {
		t.Error("switching the assistant off for one person hid it from another")
	}
}

func TestTelegramFlag_offMeansAQuietChatAndNoMessages(t *testing.T) {
	f := newOwnerFixture(t)
	ctx := context.Background()
	if _, ok := f.h.telegramChatOf(ctx, f.userID); !ok {
		t.Fatal("the owner's linked chat should be found with Telegram on")
	}

	f.model.says("nothing new")
	f.message(t, "anything new?")
	onCalls := len(f.model.requests)
	if onCalls == 0 {
		t.Fatal("control: with Telegram on, the owner's message should reach the model")
	}

	setFlag(t, f.h, featureflag.Telegram, f.userID, featureflag.Off)
	if _, ok := f.h.telegramChatOf(ctx, f.userID); ok {
		t.Error("Telegram switched off, but the server would still message the chat")
	}
	before := len(f.tg.sent(ownerChat))
	f.model.says("hello")
	f.message(t, "anything new?")
	if n := len(f.model.requests); n != onCalls {
		t.Errorf("Telegram switched off, but the chat reached the model %d more times", n-onCalls)
	}
	if after := len(f.tg.sent(ownerChat)); after != before {
		t.Errorf("Telegram switched off, but the bot answered (%d new messages)", after-before)
	}
	tg := f.settings(t)["telegram"].(map[string]any)
	if tg["available"] != false {
		t.Errorf("settings say Telegram is available: %v", tg["available"])
	}
	rec := f.do(t, f.h.CreateTelegramLinkCode, http.MethodPost, "/v1/settings/assistant/telegram/link", "")
	if rec.Code != http.StatusForbidden {
		t.Errorf("a link code was made with Telegram switched off: %d", rec.Code)
	}
}

func TestGuestChatFlag_offKeepsThePageWithoutTheModel(t *testing.T) {
	f := newChatFixture(t)
	f.throughDetails(t)
	f.model.says("happy to help")
	f.say(t, "could we do Thursday instead?")
	onCalls := f.modelCalls()
	if onCalls == 0 {
		t.Fatal("control: with guest chat on, the guest's words should reach the model")
	}
	setFlag(t, f.h, featureflag.GuestChat, f.userID, featureflag.Off)
	f.model.says("happy to help")
	f.say(t, "or Friday?")
	if n := f.modelCalls(); n != onCalls {
		t.Errorf("guest chat switched off, but the model was asked %d more times", n-onCalls)
	}
}

func TestBookByChatFlag_offHidesTheChatOnTheBookingPage(t *testing.T) {
	f := newOwnerFixture(t)
	event := func() map[string]any {
		req := httptest.NewRequest(http.MethodGet, "/v1/event-types/intro", nil)
		req.SetPathValue("slug", "intro")
		rec := httptest.NewRecorder()
		f.h.PublicEventType(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if event()["assistant_enabled"] != true {
		t.Fatal("with a model and the owner's default, the booking page chat should be on")
	}
	setFlag(t, f.h, featureflag.BookByChat, f.userID, featureflag.Off)
	if event()["assistant_enabled"] != false {
		t.Error("chat switched off, but the booking page still offers it")
	}
	body := `{"messages":[{"role":"user","content":"any time Tuesday?"}],"timezone":"UTC"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/event-types/intro/assistant", strings.NewReader(body))
	req.SetPathValue("slug", "intro")
	rec := httptest.NewRecorder()
	f.h.BookingAssistant(rec, req)
	if n := len(f.model.requests); n != 0 {
		t.Errorf("chat switched off, but a visitor's message reached the model %d times", n)
	}
	if !strings.Contains(rec.Body.String(), `"fallback":true`) {
		t.Errorf("want the slot-picker fallback, got %s", rec.Body.String())
	}
}

func TestFeatureFlagsAPI_onlyTheOwnerReadsOrChangesThem(t *testing.T) {
	f := newChatFixture(t)
	addMember(t, f.h, "u-admin")
	if _, err := f.h.db.Exec(`UPDATE users SET is_admin = 1 WHERE id = 'u-admin'`); err != nil {
		t.Fatal(err)
	}
	addMember(t, f.h, "u-friend")

	call := func(fn http.HandlerFunc, u AuthUser, method, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1/feature-flags/"+key, strings.NewReader(body))
		req.SetPathValue("key", key)
		req = req.WithContext(context.WithValue(req.Context(), ctxKeyUser, u))
		rec := httptest.NewRecorder()
		fn(rec, req)
		return rec
	}
	owner := AuthUser{ID: f.userID, IsOwner: true, IsAdmin: true}
	admin := AuthUser{ID: "u-admin", IsAdmin: true}

	if rec := call(f.h.GetFeatureFlags, admin, http.MethodGet, "", ""); rec.Code != http.StatusForbidden {
		t.Errorf("an admin who is not the owner read the flags: %d", rec.Code)
	}
	if rec := call(f.h.PutFeatureFlag, admin, http.MethodPut, "telegram", `{"user_id":"u-admin","state":"on"}`); rec.Code != http.StatusForbidden {
		t.Errorf("an admin who is not the owner changed a flag: %d", rec.Code)
	}
	if f.h.featureOn(context.Background(), "u-admin", featureflag.Telegram) {
		t.Error("the refused change took effect")
	}

	rec := call(f.h.PutFeatureFlag, owner, http.MethodPut, "telegram", `{"user_id":"u-friend","state":"on"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner switching Telegram on for a friend: %d - %s", rec.Code, rec.Body.String())
	}
	var page struct {
		People []featureFlagPerson `json:"people"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	on := map[string]bool{}
	for _, p := range page.People {
		on[p.ID] = p.On[featureflag.Telegram]
	}
	if !on["u-friend"] || on["u-admin"] {
		t.Errorf("after switching it on for the friend only: %v", on)
	}

	for name, tc := range map[string]struct {
		key, body string
		want      int
	}{
		"unknown flag":          {"no_such_flag", `{"state":"on"}`, http.StatusNotFound},
		"unknown state":         {"telegram", `{"user_id":"u-friend","state":"maybe"}`, http.StatusBadRequest},
		"kill switch on person": {"telegram", `{"user_id":"u-friend","state":"forced_off"}`, http.StatusBadRequest},
		"unknown person":        {"telegram", `{"user_id":"u-nobody","state":"on"}`, http.StatusNotFound},
	} {
		if rec := call(f.h.PutFeatureFlag, owner, http.MethodPut, tc.key, tc.body); rec.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, rec.Code, tc.want)
		}
	}
}
