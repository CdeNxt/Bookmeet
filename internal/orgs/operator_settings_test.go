package orgs

import (
	"net/http"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/uid"
)

// The settings an admin of the operator's organisation could use to become the operator,
// or to take a key BookMeet holds for every account. Each is the owner's alone there.
// (Review note 17.1.)
var operatorsSettings = []struct {
	method, path string
	body         map[string]any
}{
	// Where mail is sent from: the operator's own sign-in link would go through it.
	{"PATCH", "/v1/settings/email", map[string]any{"smtp_host": "smtp.taken.example", "smtp_port": 587, "email_from": "x@taken.example"}},
	{"POST", "/v1/settings/email/test", map[string]any{}},
	{"POST", "/v1/settings/email/rsvp-webhook", map[string]any{}},
	// A script on public pages runs in the operator's own browser session.
	{"PATCH", "/v1/settings/tracking", map[string]any{"head_html": "<script>fetch('/v1/console/organisations')</script>"}},
	{"PATCH", "/v1/settings/tracking", map[string]any{"gtm_container_id": "GTM-TAKEN1"}},
	// Stored keys, each sent to whatever endpoint is saved beside it.
	{"PATCH", "/v1/settings/llm", map[string]any{"endpoint": "https://taken.example/v1", "model": "x"}},
	{"POST", "/v1/settings/llm/test", map[string]any{"endpoint": "https://taken.example/v1", "model": "x"}},
	{"PATCH", "/v1/settings/google", map[string]any{"client_id": "taken"}},
	{"PATCH", "/v1/settings/zoom", map[string]any{"client_id": "taken"}},
	{"PATCH", "/v1/settings/livekit", map[string]any{"url": "wss://taken.example"}},
	{"PATCH", "/v1/settings/storage", map[string]any{"endpoint": "https://taken.example"}},
	{"PATCH", "/v1/settings/stripe", map[string]any{"secret_key": "taken"}},
}

func TestOperatorsSettings_anAdminWhoIsNotTheOwnerIsRefused(t *testing.T) {
	w, one, _ := consoleWorld(t)
	admin := &tenant{id: 1, userID: uid.New()}
	w.exec(1, `INSERT INTO users (id, email, name, iana_timezone, is_admin) VALUES (?, 'admin@alpha.example', 'Alpha Admin', 'UTC', 1)`, admin.userID)
	session, key := w.signIn(admin)

	// The admin is a real admin: the page that shows these settings opens for them.
	if rec := w.do("GET", "/v1/settings/tracking", nil, asSession(session)); rec.Code != http.StatusOK {
		t.Fatalf("an admin reading tracking settings = %d, want 200: %s", rec.Code, rec.Body)
	}

	for _, p := range operatorsSettings {
		for who, headers := range map[string]map[string]string{"session": asSession(session), "API key": asKey(key)} {
			rec := w.do(p.method, p.path, p.body, headers)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "only the workspace owner") {
				t.Errorf("admin's %s: %s %s = %d, want 403 for the owner only: %s", who, p.method, p.path, rec.Code, rec.Body)
			}
		}
	}

	// Nothing was saved.
	var host, head, gtm, llm string
	if err := w.org(1).db.QueryRow(`
		SELECT COALESCE(smtp_host,''), COALESCE(head_html,''), COALESCE(gtm_container_id,''), COALESCE(llm_endpoint,'')
		FROM server_settings WHERE id = 1`).Scan(&host, &head, &gtm, &llm); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(host, "taken") || head != "" || gtm != "" || strings.Contains(llm, "taken") {
		t.Fatalf("a refused change was saved: smtp_host=%q head_html=%q gtm=%q llm_endpoint=%q", host, head, gtm, llm)
	}

	// The owner still can.
	if rec := w.do("PATCH", "/v1/settings/tracking", map[string]any{"ga4_measurement_id": "G-OWNER123"}, asSession(one.session)); rec.Code != http.StatusOK {
		t.Fatalf("the owner changing tracking = %d, want 200: %s", rec.Code, rec.Body)
	}
	if rec := w.do("PATCH", "/v1/settings/email", map[string]any{"email_from_name": "Alpha"}, asSession(one.session)); rec.Code == http.StatusForbidden {
		t.Fatalf("the owner changing email settings was refused: %s", rec.Body)
	}

	// An install with no operator keeps the older rule: an admin may change settings.
	w.org(1).handler.SetOperator("")
	if rec := w.do("PATCH", "/v1/settings/tracking", map[string]any{"ga4_measurement_id": "G-ADMIN1234"}, asSession(session)); rec.Code != http.StatusOK {
		t.Fatalf("with no operator, an admin changing tracking = %d, want 200: %s", rec.Code, rec.Body)
	}
}
