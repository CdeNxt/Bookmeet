package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every way of making a personal link (web, API, MCP, Telegram, Links chat) gets the store
// from personalLinks, which hands it the plan's limit. A store made any other way would make
// links past the limit, so this fails if one appears.
func TestPlanLimits_everyLinkStoreCarriesTheLimit(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		n := strings.Count(string(src), "personallink.New(")
		want := 0
		if name == "personal_link.go" {
			want = 1 // personalLinks itself
		}
		if n != want {
			t.Errorf("%s makes the link store directly %d times: use h.personalLinks(), which carries the plan's limit", name, n)
		}
	}
	src, _ := os.ReadFile("personal_link.go")
	body := string(src)
	i := strings.Index(body, "func (h *Handler) personalLinks()")
	if i < 0 || !strings.Contains(body[i:i+600], "SetLimit(") {
		t.Error("personalLinks no longer sets the plan's limit on the store")
	}
}

// Every calendar connection the person starts goes through the plan's limit, before they
// are sent to Google or Microsoft and again where the account is saved.
func TestPlanLimits_everyCalendarConnectChecksThePlan(t *testing.T) {
	src, err := os.ReadFile("calendar.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	for _, fn := range []string{"func (h *Handler) ConnectCalendar(", "func (h *Handler) ConnectCalDAV("} {
		i := strings.Index(body, fn)
		if i < 0 {
			t.Fatalf("%s is gone: check where calendars are connected now", fn)
		}
		rest := body[i:]
		if j := strings.Index(rest[1:], "\nfunc "); j > 0 {
			rest = rest[:j]
		}
		if !strings.Contains(rest, "calendarRoomForNew(") {
			t.Errorf("%s does not check the plan before connecting", fn)
		}
	}
	for _, call := range []string{"p.Exchange(ctx,", "cc.Connect(ctx,"} {
		if !strings.Contains(body, call) {
			t.Errorf("%s no longer gets the context that carries the plan's limit (connstore.WithLimit)", call)
		}
	}
}
