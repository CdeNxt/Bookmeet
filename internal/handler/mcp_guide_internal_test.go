package handler

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// listAllTools is every tool a signed-in owner with the assistant on is offered.
func listAllTools(t *testing.T, cs *mcp.ClientSession) []*mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tools
}

// appOnly reports whether a tool is hidden from the model (visibility ["app"]).
func appOnly(tool *mcp.Tool) bool {
	ui, _ := tool.Meta["ui"].(map[string]any)
	blob, _ := json.Marshal(ui["visibility"])
	return string(blob) == `["app"]`
}

// schemaProps collects every property name in a JSON schema, at any depth, with its
// description.
func schemaProps(schema any, into map[string]string) {
	switch v := schema.(type) {
	case map[string]any:
		if props, ok := v["properties"].(map[string]any); ok {
			for name, p := range props {
				d, _ := p.(map[string]any)["description"].(string)
				if _, seen := into[name]; !seen || d != "" {
					into[name] = d
				}
			}
		}
		for _, child := range v {
			schemaProps(child, into)
		}
	case []any:
		for _, child := range v {
			schemaProps(child, into)
		}
	}
}

func toMap(t *testing.T, v any) any {
	t.Helper()
	blob, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	_ = json.Unmarshal(blob, &out)
	return out
}

var guideIdent = regexp.MustCompile("`([a-z][a-z0-9_]*)`")

// G1: the guide names every tool the model can call and nothing that is not a tool or one
// of their arguments, so a tool added, renamed or removed without the guide fails here.
func TestMCPGuide_namesEveryToolAndNoOther(t *testing.T) {
	f := newOwnerFixture(t)
	tools := listAllTools(t, connectCardApp(t, f.h))
	named := map[string]bool{}
	for _, m := range guideIdent.FindAllStringSubmatch(mcpGuide, -1) {
		named[m[1]] = true
	}
	toolNames, args := map[string]bool{}, map[string]string{}
	for _, tool := range tools {
		toolNames[tool.Name] = true
		schemaProps(toMap(t, tool.InputSchema), args)
		switch {
		case appOnly(tool) && named[tool.Name]:
			t.Errorf("the guide names %s, which only BookMeet's card may call", tool.Name)
		case !appOnly(tool) && !named[tool.Name]:
			t.Errorf("the guide does not mention %s: add it to assets/mcp-guide.md", tool.Name)
		}
	}
	for name := range named {
		if _, isArg := args[name]; !toolNames[name] && !isArg {
			t.Errorf("the guide names `%s`, which is no tool and no tool's argument", name)
		}
	}
}

// G1: the guide is what an app reads first, and what bookmeet_help returns.
func TestMCPGuide_comesFirstAndIsShort(t *testing.T) {
	f := newOwnerFixture(t)
	cs := connectCardApp(t, f.h)
	ins := cs.InitializeResult().Instructions
	guide := strings.TrimSpace(mcpGuide)
	if !strings.HasPrefix(ins, guide) {
		t.Fatalf("instructions do not start with the guide:\n%.300s", ins)
	}
	// Apps cut instructions (Claude Code at 4,096 characters, older versions at 2,048);
	// ChatGPT asks for the essentials in the first 512.
	if n := len([]rune(guide)); n > 2000 {
		t.Errorf("the guide is %d characters; keep it under 2,000", n)
	}
	first := string([]rune(guide)[:512])
	for _, must := range []string{"can't make links", "create_personal_link", "`place`"} {
		if !strings.Contains(first, must) {
			t.Errorf("the guide's first 512 characters lack %q", must)
		}
	}
	for _, must := range []string{"never make a new meeting type", "a line or two"} {
		if !strings.Contains(strings.ToLower(guide), strings.ToLower(must)) {
			t.Errorf("the guide does not say %q", must)
		}
	}
	res := callRaw(t, cs, "bookmeet_help", nil)
	if res.IsError || res.Content[0].(*mcp.TextContent).Text != ins {
		t.Errorf("bookmeet_help does not return the instructions: %+v", res.Content)
	}
}

// G2: every tool has a plain title and the right annotations. A new tool must be added here.
func TestMCPTools_titlesAndAnnotations(t *testing.T) {
	const read, write, destroy = "read", "write", "destructive"
	want := map[string]string{
		"list_event_types": read, "get_event_type": read, "get_available_slots": read,
		"get_booking": read, "list_bookings": read, "get_meeting_notes": read, "get_transcript": read,
		"bookmeet_help": read, "list_personal_links": read, "get_personal_link": read,
		"check_personal_link_offer": read, "show_calendar": read, "show_my_calendar": read,
		"card_meeting_types": read,
		"create_booking":     write, "reschedule_booking": write, "create_personal_link": write,
		"book_for_guest": write, "owner_approve": write,
		"cancel_booking": destroy, "cancel_personal_link": destroy,
	}
	f := newOwnerFixture(t)
	f.h.SetBuiltInVideoOffered(true) // so the recorded-call tools are listed too
	seen := map[string]bool{}
	for _, tool := range listAllTools(t, connectCardApp(t, f.h)) {
		seen[tool.Name] = true
		kind, ok := want[tool.Name]
		if !ok {
			t.Errorf("%s: not in this table; say whether it reads, writes or destroys", tool.Name)
			continue
		}
		if tool.Title == "" || strings.Contains(tool.Title, "_") {
			t.Errorf("%s: title %q; want plain words", tool.Name, tool.Title)
		}
		a := tool.Annotations
		if a == nil || a.DestructiveHint == nil || a.OpenWorldHint == nil {
			t.Errorf("%s: every hint must be set, got %+v", tool.Name, a)
			continue
		}
		switch kind {
		case read:
			if !a.ReadOnlyHint || *a.DestructiveHint {
				t.Errorf("%s reads: want readOnlyHint and not destructive, got %+v", tool.Name, a)
			}
		case write:
			if a.ReadOnlyHint || *a.DestructiveHint {
				t.Errorf("%s writes: want neither read-only nor destructive, got %+v", tool.Name, a)
			}
		case destroy:
			if a.ReadOnlyHint || !*a.DestructiveHint || !strings.HasPrefix(tool.Name, "cancel_") {
				t.Errorf("%s: destructiveHint is only for cancelling, got %+v", tool.Name, a)
			}
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("%s is in the table but not offered", name)
		}
	}
}

// G2: someone who says "link", "invite", "send times" or "in person" finds the link tool.
func TestMCPTools_theLinkToolIsFoundInPlainWords(t *testing.T) {
	f := newOwnerFixture(t)
	for _, tool := range listAllTools(t, connectCardApp(t, f.h)) {
		if tool.Name != "create_personal_link" {
			continue
		}
		words := strings.ToLower(tool.Title + " " + tool.Description)
		for _, w := range []string{"link", "invite", "send times", "in person"} {
			if !strings.Contains(words, w) {
				t.Errorf("create_personal_link does not say %q", w)
			}
		}
		return
	}
	t.Fatal("create_personal_link not offered")
}

// modelOnlyFields are the output fields written for the assistant: their schema description
// says so. The card must never read them.
func modelOnlyFields(t *testing.T, tools []*mcp.Tool) map[string]bool {
	out := map[string]bool{}
	for _, tool := range tools {
		props := map[string]string{}
		schemaProps(toMap(t, tool.OutputSchema), props)
		for name, d := range props {
			if strings.HasPrefix(d, "for you, the assistant") {
				out[name] = true
			}
		}
	}
	return out
}

// modelWords is what text written for the model looks like: a tool's name, an argument or
// field name, or the owner spoken of in the third person. Owner-facing text says "you".
func modelWords(t *testing.T, tools []*mcp.Tool) *regexp.Regexp {
	names := map[string]string{}
	for _, tool := range tools {
		names[tool.Name] = ""
		schemaProps(toMap(t, tool.InputSchema), names)
		schemaProps(toMap(t, tool.OutputSchema), names)
	}
	var alts []string
	for n := range names {
		if strings.Contains(n, "_") {
			alts = append(alts, regexp.QuoteMeta(n))
		}
	}
	sort.Strings(alts)
	return regexp.MustCompile(`(?i)\b(` + strings.Join(alts, "|") + `)\b|\bthe owner\b|\bcall (it|the tool|again)\b`)
}

// cardStrings is every sentence the card could show from a result: string values with a
// space in them, outside the model-only fields, plus the owner's refusal sentence.
func cardStrings(v any, skip map[string]bool, into *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if !skip[k] {
				cardStrings(child, skip, into)
			}
		}
	case []any:
		for _, child := range x {
			cardStrings(child, skip, into)
		}
	case string:
		if strings.Contains(x, " ") {
			*into = append(*into, x)
		}
	}
}

// G4: no card shows text written for the model, in any result the card draws.
func TestMCPCards_noCardShowsModelWords(t *testing.T) {
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`UPDATE event_types SET allow_in_person = 1 WHERE id = ?`, f.etID); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOOKMEET_GOOGLE_PLACES_KEY", "test-key")
	old := searchPlaces
	searchPlaces = func(_ context.Context, q, _ string) ([]string, error) {
		if q == "Nowhere at all" {
			return nil, nil
		}
		return []string{"Equator Coffee, 100 Example Street, Mill Valley", "Equator Coffee, 220 Sample Avenue, Sausalito"}, nil
	}
	t.Cleanup(func() { searchPlaces = old })
	f.closeDay(t, 4)
	cs := connectCardApp(t, f.h)
	tools := listAllTools(t, cs)
	skip, model := modelOnlyFields(t, tools), modelWords(t, tools)
	if !skip["advice"] || !skip["verdict_text"] {
		t.Fatalf("advice and verdict_text must be marked as the assistant's: %v", skip)
	}

	// The card's own source reads no model-only field and draws no tool's text content.
	card, err := os.ReadFile("assets/mcp-card.html")
	if err != nil {
		t.Fatal(err)
	}
	for name := range skip {
		if regexp.MustCompile(`[.\["']` + name + `\b`).Match(card) {
			t.Errorf("the card reads %s, which is written for the assistant", name)
		}
	}
	for _, line := range strings.Split(string(card), "\n") {
		if strings.Contains(line, "textOf(") && !strings.Contains(line, "function textOf") && !strings.Contains(line, "var said") {
			t.Errorf("the card draws a tool's text content, which is the model's: %s", strings.TrimSpace(line))
		}
	}

	withPlace := func(q, place string) map[string]any {
		a := offerArgs(3, "09:00", "11:00")
		a["place_query"] = q
		if place != "" {
			a["place"] = place
		}
		return a
	}
	cases := []struct {
		name, tool string
		args       map[string]any
	}{
		{"place to pick", "check_personal_link_offer", withPlace("Equator Coffee", "")},
		{"no place found", "check_personal_link_offer", withPlace("Nowhere at all", "")},
		{"a place not found for it", "create_personal_link", withPlace("Equator Coffee", "1 Made Up Road")},
		{"create before a place is picked", "create_personal_link", withPlace("Equator Coffee", "")},
		{"a closed day", "check_personal_link_offer", offerArgs(4, "09:00", "11:00")},
		{"approval for a closed day", "create_personal_link", offerArgs(4, "09:00", "11:00")},
		{"a link made", "create_personal_link", offerArgs(3, "09:00", "11:00")},
		{"the links", "list_personal_links", nil},
		{"a booking", "book_for_guest", map[string]any{"guest_name": "Ann Agent", "guest_email": "ann@example.com", "event_type": "intro", "date": date(3), "time": "13:00"}},
		{"a taken time", "book_for_guest", map[string]any{"guest_name": "Bo", "guest_email": "bo@example.com", "event_type": "intro", "date": date(3), "time": "13:00"}},
		{"a closed day booking", "book_for_guest", map[string]any{"guest_name": "Bo", "guest_email": "bo@example.com", "event_type": "intro", "date": date(4), "time": "10:00"}},
		{"the calendar", "show_calendar", map[string]any{"date": date(3), "days": 2}},
	}
	var linkID string
	check := func(name string, res *mcp.CallToolResult) {
		t.Helper()
		var shown []string
		if res.IsError {
			s, _ := res.Meta[ownerTextMeta].(string)
			if s == "" {
				t.Errorf("%s: a refusal with no sentence for the owner, so the card can only say it failed: %s", name, fmtJSON(res.Content))
			}
			shown = append(shown, s)
		} else {
			cardStrings(toMap(t, res.StructuredContent), skip, &shown)
		}
		for _, s := range shown {
			if m := model.FindString(s); m != "" {
				t.Errorf("%s: the card would show %q, written for the model (%q)", name, s, m)
			}
		}
	}
	for _, c := range cases {
		res := callRaw(t, cs, c.tool, c.args)
		check(c.name, res)
		var made struct {
			LinkID string `json:"link_id"`
		}
		_ = json.Unmarshal([]byte(fmtJSON(res.StructuredContent)), &made)
		if c.name == "a link made" {
			linkID = made.LinkID
		}
	}
	if linkID == "" {
		t.Fatal("no link was made")
	}
	check("one link", callRaw(t, cs, "get_personal_link", map[string]any{"link_id": linkID}))
	check("cancel", callRaw(t, cs, "cancel_personal_link", map[string]any{"link_id": linkID}))
	again := callRaw(t, cs, "cancel_personal_link", map[string]any{"link_id": linkID})
	if !again.IsError || again.Meta[ownerTextMeta] == nil {
		t.Errorf("a second cancel has no sentence for the owner: %+v", again)
	}
	check("cancel again", again)

	// Asked to make an in-person link straight away, a card app gets the offer with the
	// place buttons, and no link until the owner taps.
	before := f.count(t, `SELECT COUNT(*) FROM personal_links`)
	direct := callRaw(t, cs, "create_personal_link", withPlace("Equator Coffee", ""))
	var waiting createPersonalLinkOut
	structured(t, direct, &waiting)
	if direct.IsError || waiting.URL != "" || waiting.Offer == nil || len(waiting.Offer.PlaceOptions) != 2 {
		t.Errorf("create before a place is picked, on a card app = %+v (error %v)", waiting, direct.IsError)
	}
	if after := f.count(t, `SELECT COUNT(*) FROM personal_links`); after != before {
		t.Errorf("a link was made before the owner picked a place")
	}

	// The place question is the card's buttons; the note under them is the owner's.
	var picked mcpOfferCheck
	structured(t, callRaw(t, cs, "check_personal_link_offer", withPlace("Equator Coffee", "")), &picked)
	if len(picked.PlaceOptions) != 2 || picked.OwnerNote == "" || strings.Contains(picked.OwnerNote, "place_options") {
		t.Errorf("the place check = %+v", picked)
	}
}
