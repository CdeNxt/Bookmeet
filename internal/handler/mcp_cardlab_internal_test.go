//go:build cardlab

package handler

// A stand-in for an AI app, to click through BookMeet's card in a browser against the real
// tools. It is a tool for a person, not a check: it is left out of every normal run.
//
//	CARDLAB_PORT=3078 go test -tags cardlab -run TestCardLab -timeout 0 ./internal/handler/
//
// Then open http://localhost:3078. The left side starts the calls an assistant would make;
// the right side is the card, and under it everything the card told the assistant.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/calendar"
	"github.com/calnode/calnode/internal/slots"
)

func TestCardLab(t *testing.T) {
	port := os.Getenv("CARDLAB_PORT")
	if port == "" {
		t.Skip("set CARDLAB_PORT to run the card lab")
	}
	f := newOwnerFixture(t)
	f.closeDay(t, 3)
	// Day 4 is a short day, 9 to 1, so "Limit to available hours" has something to trim.
	short := int(time.Now().UTC().AddDate(0, 0, 4).Weekday())
	if _, err := f.h.db.Exec(`UPDATE availability_rules SET start_time = '09:00', end_time = '13:00' WHERE day_of_week = ?`, short); err != nil {
		t.Fatal(err)
	}
	if rec := f.createEventType(t, "coffee", "calendar"); rec.Code != http.StatusCreated {
		t.Fatalf("create event type: %d", rec.Code)
	}
	if _, err := f.h.db.Exec(`UPDATE event_types SET name = 'Coffee', duration_minutes = 45, allow_in_person = 1 WHERE slug = 'coffee'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.db.Exec(`UPDATE event_types SET name = 'Intro call' WHERE slug = 'intro'`); err != nil {
		t.Fatal(err)
	}
	// Something on the calendar on day 2, and a normal working week, for the calendar card.
	d2, _ := time.Parse("2006-01-02", date(2))
	f.cal.mu.Lock()
	at := func(h, m int) time.Time { return d2.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	f.cal.busy = []slots.Interval{{Start: at(9, 0), End: at(10, 0)}, {Start: at(11, 30), End: at(13, 0)}, {Start: at(14, 0), End: at(15, 30)}, {Start: at(16, 0), End: at(16, 30)}}
	// Named events, two of them at once, an all-day one, and a busy time nothing names (4pm).
	f.cal.titled = []calendar.BusyEvent{
		{Title: "Stand-up", Start: at(9, 0), End: at(9, 30)},
		{Title: "Dentist", Start: at(11, 30), End: at(12, 30)},
		{Title: "Lunch with Sam", Start: at(12, 0), End: at(13, 0)},
		{Title: "Quarterly planning review", Start: at(14, 0), End: at(15, 30)},
		{Title: "School holiday", Start: d2, End: d2.AddDate(0, 0, 1), AllDay: true},
	}
	f.cal.mu.Unlock()
	if _, err := f.h.db.Exec(`UPDATE availability_rules SET start_time = '09:00', end_time = '17:00' WHERE start_time = '00:00'`); err != nil {
		t.Fatal(err)
	}
	// The owner in Pacific time, like J, so the card's zone line reads as it does for him.
	if _, err := f.h.db.Exec(`UPDATE users SET iana_timezone = 'America/Los_Angeles'`); err != nil {
		t.Fatal(err)
	}
	// A stand-in place search, for the in-person place question.
	t.Setenv("BOOKMEET_GOOGLE_PLACES_KEY", "cardlab")
	searchPlaces = func(context.Context, string, string) ([]string, error) {
		return []string{"Equator Coffee, 100 Example Street, Mill Valley", "Equator Coffee, 220 Sample Avenue, Sausalito"}, nil
	}
	cs := connectCardApp(t, f.h)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(cardLabHost))
	})
	mux.HandleFunc("/card", func(w http.ResponseWriter, _ *http.Request) {
		page, err := os.ReadFile("assets/mcp-card.html") // from disk: edit, reload, no rebuild
		if err != nil {
			page = []byte(mcpCardHTML)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
	})
	mux.HandleFunc("/dates", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"open": date(2), "closed": date(3), "later": date(4)})
	})
	mux.HandleFunc("/call", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: in.Name, Arguments: in.Arguments})
		if err != nil {
			res = &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
	t.Logf("card lab on http://localhost:%s", port)
	if err := http.ListenAndServe("127.0.0.1:"+port, mux); err != nil {
		t.Fatal(err)
	}
}

const cardLabHost = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>BookMeet card lab</title>
<style>
body { font: 14px system-ui, sans-serif; margin: 0; padding: 12px; background: #f3f2f6; color: #1c1b22; }
body.dark { background: #0f0e13; color: #f1eff6; }
.starts { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 10px; }
.starts button { font: inherit; padding: 6px 10px; border-radius: 8px; border: 1px solid #bbb; background: #fff; cursor: pointer; }
iframe { width: 100%; max-width: 540px; border: 0; display: block; }
#said { white-space: pre-wrap; font-size: 12px; color: #555; margin-top: 12px; max-width: 540px; }
body.dark #said { color: #aaa; }
</style></head><body>
<div class="starts" id="starts"></div>
<iframe id="card" title="BookMeet card"></iframe>
<div id="said"><strong>Told to the assistant:</strong></div>
<script>
var frame = document.getElementById("card"), said = document.getElementById("said");
var current = null, dark = false;
function post(m) { frame.contentWindow.postMessage(m, "*"); }
function call(name, args) {
  return fetch("/call", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: name, arguments: args || {} }) }).then(function (r) { return r.json(); });
}
window.addEventListener("message", function (e) {
  var m = e.data;
  if (!m || m.jsonrpc !== "2.0" || e.source !== frame.contentWindow) return;
  if (m.method === "ui/initialize") post({ jsonrpc: "2.0", id: m.id, result: { hostContext: { theme: dark ? "dark" : "light", toolInfo: { tool: { name: current.name } } } } });
  else if (m.method === "ui/notifications/initialized") {
    post({ jsonrpc: "2.0", method: "ui/notifications/tool-input", params: { arguments: current.args } });
    call(current.name, current.args).then(function (res) { post({ jsonrpc: "2.0", method: "ui/notifications/tool-result", params: res }); });
  } else if (m.method === "ui/notifications/size-changed") frame.style.height = m.params.height + "px";
  else if (m.method === "tools/call") call(m.params.name, m.params.arguments).then(function (res) { post({ jsonrpc: "2.0", id: m.id, result: res }); });
  else if (m.method === "ui/update-model-context") {
    var d = document.createElement("div"); d.textContent = "• " + m.params.content[0].text; said.appendChild(d);
    post({ jsonrpc: "2.0", id: m.id, result: {} });
  }
});
function start(name, args) { current = { name: name, args: args }; frame.style.height = "80px"; frame.src = "/card?" + Date.now(); }
fetch("/dates").then(function (r) { return r.json(); }).then(function (d) {
  var starts = [
    ["Offer, no name", "check_personal_link_offer", { event_type: "intro", windows: [{ date: d.open, start: "10:00", end: "12:00" }] }],
    ["Offer for Ann", "check_personal_link_offer", { event_type: "intro", guest_name: "Ann Agent", topic: "Kick-off", windows: [{ date: d.open, start: "10:00", end: "12:00" }, { date: d.later }] }],
    ["Offer outside hours", "check_personal_link_offer", { event_type: "intro", guest_name: "Bo Late", windows: [{ date: d.closed, start: "09:00", end: "11:00" }] }],
    ["Offer past my hours", "check_personal_link_offer", { event_type: "intro", guest_name: "Fay Long", windows: [{ date: d.later, start: "08:00", end: "18:00" }, { date: d.closed, start: "09:00", end: "11:00" }] }],
    ["Create for Cy", "create_personal_link", { event_type: "coffee", guest_name: "Cy Maker", windows: [{ date: d.open, start: "13:00", end: "16:00" }] }],
    ["Create outside hours", "create_personal_link", { event_type: "intro", guest_name: "Di Early", windows: [{ date: d.closed, start: "09:00", end: "11:00" }] }],
    ["In person, pick a place", "create_personal_link", { event_type: "coffee", guest_name: "Alex Rivera", windows: [{ date: d.open, start: "10:00", end: "12:00" }], place_query: "Equator Coffee" }],
    ["Book Ann at 10 AM", "book_for_guest", { event_type: "intro", guest_name: "Ann Agent", guest_email: "ann@example.com", date: d.open, time: "10:00" }],
    ["List links", "list_personal_links", {}],
    ["Calendar, one day", "show_calendar", { date: d.open }],
    ["Calendar, a week", "show_calendar", { date: d.open, days: 7, event_type: "coffee" }]
  ];
  starts.forEach(function (s) {
    var b = document.createElement("button"); b.textContent = s[0];
    b.onclick = function () { start(s[1], s[2]); };
    document.getElementById("starts").appendChild(b);
  });
  var t = document.createElement("button"); t.textContent = "Light / dark"; t.id = "theme";
  t.onclick = function () { dark = !dark; document.body.classList.toggle("dark", dark); post({ jsonrpc: "2.0", method: "ui/notifications/host-context-changed", params: { theme: dark ? "dark" : "light" } }); };
  document.getElementById("starts").appendChild(t);
});
</script></body></html>`
