package orgs

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/uid"
)

func TestClashingPublicAddressesAreRefused(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	for _, pair := range [][2]*tenant{{one, two}, {two, one}} {
		me, other := pair[0], pair[1]
		meeting := map[string]any{"slug": other.slug, "name": "copycat", "duration_minutes": 30}
		for what, rec := range map[string]int{
			"meeting type":         w.do("POST", "/v1/event-types", meeting, asKey(me.apiKey)).Code,
			"renamed meeting type": w.do("POST", "/v1/event-types", map[string]any{"slug": me.tag + "-spare", "name": "spare", "duration_minutes": 30}, asKey(me.apiKey)).Code,
			"handle":               w.do("PATCH", "/v1/users/me", map[string]any{"handle": other.handle}, asKey(me.apiKey)).Code,
			"team":                 w.do("POST", "/v1/teams", map[string]any{"name": "copycat", "slug": other.teamSlug}, asKey(me.apiKey)).Code,
			"renamed team":         w.do("PATCH", "/v1/teams/"+me.teamID, map[string]any{"slug": other.teamSlug}, asKey(me.apiKey)).Code,
		} {
			want := http.StatusConflict
			if what == "renamed meeting type" {
				want = http.StatusCreated
			}
			if rec != want {
				t.Errorf("%s: %s: %d, want %d", me.tag, what, rec, want)
			}
		}
		if rec := w.do("PATCH", "/v1/event-types/"+me.tag+"-spare", map[string]any{"slug": other.slug}, asKey(me.apiKey)); rec.Code != http.StatusConflict {
			t.Errorf("%s: rename onto %s: %d %s", me.tag, other.slug, rec.Code, rec.Body)
		}
	}
	// A copy skips a name the other organisation holds.
	w.call(two, "POST", "/v1/event-types", map[string]any{"slug": one.slug + "-copy", "name": "taken", "duration_minutes": 30})
	if got := w.call(one, "POST", "/v1/event-types/"+one.slug+"/duplicate", nil)["slug"]; got != one.slug+"-copy-2" {
		t.Errorf("copy was named %v", got)
	}
}

// Links carrying an old address are still out in the world, so it never changes hands.
func TestAFreedAddressStaysWithItsOrganisation(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	w.call(one, "PATCH", "/v1/users/me", map[string]any{"handle": "alpha-new-handle"})
	if _, err := w.central.Exec(`UPDATE public_names SET claimed_at = ?`, time.Now().Add(-24*time.Hour).UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if rec := w.do("PATCH", "/v1/users/me", map[string]any{"handle": one.handle}, asKey(two.apiKey)); rec.Code != http.StatusConflict {
		t.Fatalf("another organisation took it: %d", rec.Code)
	}
	w.call(one, "PATCH", "/v1/users/me", map[string]any{"handle": one.handle}) // its own holder may return to it
}

// An organisation never receives the keys to the bucket that holds everyone's backups.
func TestOtherOrganisationsGetNoPlatformStorage(t *testing.T) {
	t.Setenv("LITESTREAM_REPLICA_URL", "s3://backup-bucket-name/path")
	t.Setenv("LITESTREAM_ACCESS_KEY_ID", "k")
	t.Setenv("LITESTREAM_SECRET_ACCESS_KEY", "s")
	t.Setenv("LITESTREAM_ENDPOINT", "https://backup-endpoint.example")
	w := newWorld(t)
	for _, v := range w.tenants {
		rec := w.do("GET", "/v1/settings/storage", nil, asKey(v.apiKey))
		if rec.Code != 200 {
			t.Fatalf("%s: %d", v.tag, rec.Code)
		}
		body, first := rec.Body.String(), v.id == DefaultOrg
		if got := strings.Contains(body, `"recordings_storage_ready":true`); got != first {
			t.Errorf("%s: storage ready = %t: %s", v.tag, got, body)
		}
		if got := strings.Contains(body, "backup-bucket-name") || strings.Contains(body, "backup-endpoint"); got != first {
			t.Errorf("%s: shows the backup location = %t", v.tag, got)
		}
	}
}

// A calendar or Zoom connection finishes only for the person who started it.
func TestAccountConnectionNeedsTheStartersOwnBrowser(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	for _, app := range []string{"google", "zoom"} {
		w.call(two, "PATCH", "/v1/settings/"+app, map[string]any{"client_id": "test-client", "client_secret": "test-secret"})
	}
	for _, provider := range []string{"calendar", "zoom"} {
		rec := w.do("GET", "/v1/"+provider+"/connect", nil, asSession(two.session))
		to, err := url.Parse(rec.Header().Get("Location"))
		if err != nil || to.Query().Get("state") == "" {
			t.Fatalf("%s connect: %d %s", provider, rec.Code, rec.Body)
		}
		callback := "/v1/" + provider + "/callback?code=x&state=" + url.QueryEscape(to.Query().Get("state"))
		for who, auth := range map[string]map[string]string{"a stranger": nil, "someone signed in elsewhere": asSession(one.session)} {
			if rec := w.do("GET", callback, nil, auth); rec.Code != http.StatusForbidden {
				t.Errorf("%s callback by %s: %d %s", provider, who, rec.Code, rec.Body)
			}
		}
	}
}

// Each organisation's background worker sends its own mail through its own server.
func TestBackgroundWorkStaysInItsOrganisation(t *testing.T) {
	w := newWorld(t)
	for _, v := range w.tenants {
		w.exec(v.id, `UPDATE bookings SET start_at = ?, end_at = ?`,
			time.Now().Add(time.Hour).UTC().Format(time.RFC3339), time.Now().Add(90*time.Minute).UTC().Format(time.RFC3339))
		w.exec(v.id, `DELETE FROM jobs`)
		w.exec(v.id, `INSERT INTO jobs (id, type, payload, run_at) VALUES (?, 'reminder.send', ?, ?)`,
			uid.New(), fmt.Sprintf(`{"booking_id":%q,"hours_before":1}`, v.bookingID), time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
	}
	deadline := time.Now().Add(30 * time.Second)
	for _, v := range w.tenants {
		for {
			var left int
			if err := w.org(v.id).db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = 'reminder.send' AND status <> 'done'`).Scan(&left); err != nil {
				t.Fatal(err)
			}
			if left == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: its reminder never ran", v.tag)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	for _, v := range w.tenants {
		other := w.tenants[3-v.id]
		reminders := 0
		for _, msg := range v.mail.messages() {
			if strings.Contains(msg, other.secret) || strings.Contains(msg, "guest-"+other.tag) {
				t.Errorf("%s's mail server was given %s data:\n%.600s", v.tag, other.tag, msg)
			}
			if strings.Contains(strings.ToLower(msg), "reminder") && strings.Contains(msg, "guest-"+v.tag) {
				reminders++
			}
		}
		if reminders == 0 {
			t.Errorf("%s: no reminder reached its guest; %d messages", v.tag, len(v.mail.messages()))
		}
	}
}

// The database an install already has becomes organisation 1 where it is: nothing in it
// is moved or rewritten, and its existing credentials keep working.
func TestExistingDataBecomesOrganisationOne(t *testing.T) {
	dir := t.TempDir()
	cfg, first := startFirst(t, dir)
	h := handler.New(first, quiet)
	v := newTenant(1, "alpha")
	var err error
	if v.userID, err = h.CreateOwner(context.Background(), v.secret+" Owner", v.email, v.password, "UTC"); err != nil {
		t.Fatal(err)
	}
	central, err := OpenCentral(context.Background(), Layout{DatabaseURL: cfg.DatabaseURL, DataDir: cfg.DataDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { central.Close() })
	m := startManager(t, cfg, central, first)
	single := &world{t: t, m: m, h: m.Handler(), cfg: cfg, central: central, tenants: map[int64]*tenant{1: v}}
	single.seed(v)
	before := single.snapshot(1)

	// Start again, as after a deploy.
	again := startManager(t, cfg, central, first)
	restarted := &world{t: t, m: again, h: again.Handler(), cfg: cfg, central: central, tenants: single.tenants}
	if diff := changed(before, restarted.snapshot(1)); len(diff) > 0 {
		t.Errorf("starting with organisations changed existing data: %s", strings.Join(diff, "\n"))
	}
	for _, path := range []string{"/book/" + v.slug, "/u/" + v.handle, "/i/" + v.linkToken, "/manage/" + v.manageToken} {
		if rec := restarted.do("GET", path, nil, nil); rec.Code != 200 {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
	}
	if res := restarted.tool(v.apiKey, "list_event_types", map[string]any{}); res.isError {
		t.Errorf("existing key over MCP: %s", res.text)
	}
}

// A broken organisation, or a missing file, never takes the others down or gets an empty
// database put in its place.
func TestOneBrokenOrganisationDoesNotStopBooking(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	l := w.m.layout
	if _, err := w.central.Exec(`INSERT INTO organisations (id, name, ready, created_at) VALUES (3, 'lost', 1, ?)`, now()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(l.OrgDir(4), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.OrgDatabasePath(4), []byte("not a database at all, just noise"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.central.Exec(`INSERT INTO organisations (id, name, ready, created_at) VALUES (4, 'corrupt', 1, ?)`, now()); err != nil {
		t.Fatal(err)
	}
	w.m.Reload(context.Background())
	if got := fmt.Sprint(w.m.IDs()); got != "[1 2]" {
		t.Errorf("serving %s", got)
	}
	if _, err := os.Stat(l.OrgDatabasePath(3)); !os.IsNotExist(err) {
		t.Error("a database was created for an organisation whose file is missing")
	}
	// The central database going away leaves booking pages answering.
	w.central.Close()
	if rec := w.do("GET", "/healthz", nil, nil); rec.Code != 200 {
		t.Errorf("health: %d", rec.Code)
	}
	if rec := w.do("GET", "/book/"+one.slug, nil, nil); rec.Code != 200 {
		t.Errorf("organisation 1's booking page without the central database: %d", rec.Code)
	}
	if res := w.do("GET", "/v1/users/me", nil, asKey(two.apiKey)); res.Code != 200 {
		t.Errorf("signed-in requests without the central database: %d", res.Code)
	}
}

// How much fifty organisations cost. Run with BOOKMEET_MEASURE=1.
func TestMemoryOfFiftyOrganisations(t *testing.T) {
	if os.Getenv("BOOKMEET_MEASURE") == "" {
		t.Skip("a measurement, not a check")
	}
	w := newWorld(t)
	report := func(when string) {
		debug.FreeOSMemory()
		var s runtime.MemStats
		runtime.ReadMemStats(&s)
		t.Logf("%s: heap in use %d MB, stacks %d MB, held from the system %d MB, %d goroutines",
			when, s.HeapInuse>>20, s.StackInuse>>20, (s.Sys-s.HeapReleased)>>20, runtime.NumGoroutine())
	}
	report("2 organisations")
	for i := 3; i <= 50; i++ {
		if _, err := Create(context.Background(), w.central, &w.cfg, w.secrets, "org",
			Owner{Name: "Owner", Email: fmt.Sprintf("o%d@example.com", i), Password: "correct-horse-battery-1"}, quiet); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	w.m.Reload(context.Background())
	took := time.Since(start)
	report(fmt.Sprintf("%d organisations", len(w.m.IDs())))
	t.Logf("the last 48 opened in %s", took)
}

// Every organisation's pages share one web origin, so only the first may add scripts.
func TestOtherOrganisationsCannotPutScriptsOnPublicPages(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	const script = `<script>window.injected=1</script>`
	for _, body := range []map[string]any{
		{"head_html": script}, {"gtm_container_id": "GTM-ABCDEF"}, {"ga4_measurement_id": "G-ABCDEF1"}, {"csp_allow": "https://evil.example"},
	} {
		if rec := w.do("PATCH", "/v1/settings/tracking", body, asKey(two.apiKey)); rec.Code != http.StatusForbidden {
			t.Errorf("%v: %d %s", body, rec.Code, rec.Body)
		}
	}
	// Even a value already in the database is never put on a page.
	w.exec(2, `UPDATE server_settings SET head_html = ?, gtm_container_id = 'GTM-ABCDEF' WHERE id = 1`, script)
	for _, path := range []string{"/book/" + two.slug, "/u/" + two.handle, "/team/" + two.teamSlug, "/manage/" + two.manageToken} {
		rec := w.do("GET", path, nil, nil)
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "window.injected") || strings.Contains(rec.Body.String(), "GTM-ABCDEF") {
			t.Errorf("GET %s: %d, script present", path, rec.Code)
		}
	}
	w.call(one, "PATCH", "/v1/settings/tracking", map[string]any{"head_html": script})
	if rec := w.do("GET", "/book/"+one.slug, nil, nil); !strings.Contains(rec.Body.String(), "window.injected") {
		t.Error("the first organisation lost its own code injection")
	}
}
