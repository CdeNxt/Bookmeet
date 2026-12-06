package handler

import (
	"encoding/json"
	"strings"
	"testing"
)

// A person's event types are their own on the AI-app tools too: an admin in the same
// account neither lists nor opens another person's type through MCP (J, 2026-12-05).
func TestMCP_anAdminNeitherListsNorOpensAnotherPersonsEventType(t *testing.T) {
	f := newOwnerFixture(t)
	if _, err := f.h.db.Exec(`INSERT INTO users (id,email,name,iana_timezone,is_admin) VALUES ('u-admin','admin@example.com','Ada Admin','UTC',1)`); err != nil {
		t.Fatal(err)
	}

	admin := connectMCPAs(t, f.h, "u-admin")
	listed, _ := json.Marshal(callRaw(t, admin, "list_event_types", map[string]any{}))
	if strings.Contains(string(listed), "intro") {
		t.Errorf("an admin's list_event_types shows another person's type: %s", listed)
	}
	if msg := toolError(t, admin, "get_event_type", map[string]any{"event_type_id": "intro"}); !strings.Contains(msg, "not found") {
		t.Errorf("an admin opened another person's type through get_event_type: %s", msg)
	}

	// Its owner still sees and opens it.
	owner := connectMCPAs(t, f.h, f.userID)
	listed, _ = json.Marshal(callRaw(t, owner, "list_event_types", map[string]any{}))
	if !strings.Contains(string(listed), "intro") {
		t.Errorf("the owner's list_event_types lost their own type: %s", listed)
	}
	opened, _ := json.Marshal(callRaw(t, owner, "get_event_type", map[string]any{"event_type_id": "intro"}))
	if !strings.Contains(string(opened), `"duration_minutes"`) {
		t.Errorf("the owner could not open their own type: %s", opened)
	}
}
