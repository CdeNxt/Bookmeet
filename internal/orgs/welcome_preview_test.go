package orgs

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/branding"
	"github.com/calnode/calnode/internal/uid"
)

// Spec step 6: a preview of the real page with unsaved welcome text.

func previewPath(page string, copy map[string]string) string {
	raw, _ := json.Marshal(copy)
	return "/v1/settings/branding/preview?page=" + page + "&copy=" + url.QueryEscape(string(raw))
}

// copyOnPage is the welcome text a page carries (the skin draws it from this meta tag).
func copyOnPage(t *testing.T, body string) map[string]string {
	t.Helper()
	const start = `<meta name="bookmeet-copy" content="`
	i := strings.Index(body, start)
	if i < 0 {
		t.Fatal("no bookmeet-copy meta on the page")
	}
	rest := body[i+len(start):]
	var c map[string]string
	if err := json.Unmarshal([]byte(html.UnescapeString(rest[:strings.Index(rest, `"`)])), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// Every field: a unique string shows in the preview of its page, unsaved; saving puts the
// same string on the public page. The preview writes nothing.
func TestWelcomePreview_everyFieldPreviewsThenSaves(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	w.org(2).handler.SetHosted(true)
	w.exec(two.id, `UPDATE users SET handle = ? WHERE id = ?`, two.handle, two.userID)
	before := w.call(two, "GET", "/v1/settings/branding", nil)["public_copy"]

	pageOf := func(key string) string {
		switch {
		case strings.HasPrefix(key, "manage_"):
			return "manage"
		case strings.HasPrefix(key, "directory_"):
			return "directory"
		}
		return "booking"
	}
	public := map[string]string{"booking": "/book/" + two.slug, "manage": "/manage/" + two.manageToken, "directory": "/u/" + two.handle}

	for key := range branding.DefaultPublicCopy() {
		marker := "Preview-" + key + "-" + uid.New()[:8]
		rec := w.do("GET", previewPath(pageOf(key), map[string]string{key: marker}), nil, asSession(two.session))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: preview %d: %s", key, rec.Code, rec.Body)
		}
		if got := copyOnPage(t, rec.Body.String())[key]; got != marker {
			t.Errorf("%s: preview carries %q, want %q", key, got, marker)
		}
		if after := w.call(two, "GET", "/v1/settings/branding", nil)["public_copy"]; !jsonEqual(before, after) {
			t.Fatalf("%s: the preview saved something", key)
		}
		// Saved, the public page carries the same text.
		w.call(two, "PATCH", "/v1/settings/branding", map[string]any{"public_copy": map[string]string{key: marker}, "business_name": "Bravo"})
		if got := copyOnPage(t, w.do("GET", public[pageOf(key)], nil, nil).Body.String())[key]; got != marker {
			t.Errorf("%s: public %s page carries %q after saving, want %q", key, pageOf(key), got, marker)
		}
		before = w.call(two, "GET", "/v1/settings/branding", nil)["public_copy"]
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Signed out, the preview is refused; a member who can't open Booking page settings is too.
// It may be framed only by BookMeet's own pages, and the public pages still by none.
func TestWelcomePreview_whoMayOpenItAndWhoMayFrameIt(t *testing.T) {
	w := newWorld(t)
	one, two := w.tenants[1], w.tenants[2]
	w.org(2).handler.SetHosted(true)
	if rec := w.do("GET", previewPath("booking", nil), nil, nil); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("signed out: preview = %d, want refused", rec.Code)
	} else if strings.Contains(rec.Body.String(), "bookmeet-copy") {
		t.Error("signed out: the refusal carries a page")
	}
	member := &tenant{id: one.id, userID: uid.New()}
	w.exec(one.id, `INSERT INTO users (id, email, name, iana_timezone) VALUES (?, 'm@alpha.example', 'Member', 'UTC')`, member.userID)
	ms, _ := w.signIn(member)
	if rec := w.do("GET", previewPath("booking", nil), nil, asSession(ms)); rec.Code != http.StatusForbidden {
		t.Errorf("member: preview = %d, want 403", rec.Code)
	}
	for _, bad := range []string{previewPath("settings", nil), "/v1/settings/branding/preview?page=booking&copy=" + url.QueryEscape(`{"not_a_field":"x"}`)} {
		if rec := w.do("GET", bad, nil, asSession(two.session)); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", bad, rec.Code)
		}
	}
	rec := w.do("GET", previewPath("booking", nil), nil, asSession(two.session))
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("preview CSP %q; want frame-ancestors 'self'", csp)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Errorf("preview X-Frame-Options %q", got)
	}
	if !strings.Contains(rec.Body.String(), `<meta name="bookmeet-page" content="booking">`) || !strings.Contains(rec.Body.String(), `noindex`) {
		t.Error("preview does not name its page or keep out of search")
	}
	if pub := w.do("GET", "/book/"+two.slug, nil, nil); !strings.Contains(pub.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error("the public page lost frame-ancestors 'none'")
	}
}

// A preview is not a visit and does nothing (round 1): no tracking or custom head code in
// it, and before any of the page's scripts a guard refuses every request that is not a read.
func TestWelcomePreview_noTrackingAndSendsNothing(t *testing.T) {
	w := newWorld(t)
	// The operator's organisation: only it may put scripts on its pages (scriptsRefused).
	two := w.tenants[1]
	w.exec(two.id, `UPDATE server_settings SET head_html = '<script>window.TRACKED_HEAD=1</script>', gtm_container_id = 'GTM-PREVIEW', ga4_measurement_id = 'G-PREVIEW1', datalayer_enabled = 1 WHERE id = 1`)

	if pub := w.do("GET", "/book/"+two.slug, nil, nil).Body.String(); !strings.Contains(pub, "TRACKED_HEAD") || !strings.Contains(pub, "GTM-PREVIEW") {
		t.Fatal("the public page should carry the account's tracking (else this test proves nothing)")
	}
	for _, page := range []string{"booking", "manage", "directory"} {
		w.exec(two.id, `UPDATE users SET handle = ? WHERE id = ?`, two.handle, two.userID)
		body := w.do("GET", previewPath(page, nil), nil, asSession(two.session)).Body.String()
		for _, tracked := range []string{"TRACKED_HEAD", "GTM-PREVIEW", "G-PREVIEW1", "googletagmanager", "dataLayer"} {
			if strings.Contains(body, tracked) {
				t.Errorf("%s preview carries tracking: %s", page, tracked)
			}
		}
		guard := strings.Index(body, "preview: nothing is sent")
		first := strings.Index(body, "<script")
		if guard < 0 || strings.Index(body[first:], "preview: nothing is sent") < 0 || strings.LastIndex(body[:guard], "<script") != first {
			t.Errorf("%s preview: the send guard is not the first script", page)
		}
	}
}

// The preview follows the plan rules: a Free account's stored Pro looks don't show in it,
// and it gets the bigger "Powered by BookMeet", as its guests do.
func TestWelcomePreview_followsThePlan(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	w.org(2).handler.SetHosted(true)
	w.setPlan(two.id, "pro")
	w.call(two, "PATCH", "/v1/settings/branding", map[string]any{"public_theme": "dark", "glass_tint": 90, "business_name": "Bravo"})

	look := func() string {
		rec := w.do("GET", previewPath("booking", map[string]string{"booking_title": "Hello"}), nil, asSession(two.session))
		if rec.Code != 200 {
			t.Fatalf("preview %d", rec.Code)
		}
		return rec.Body.String()
	}
	if b := look(); !strings.Contains(b, `content="dark"`) || !strings.Contains(b, `data-powered="small"`) {
		t.Error("Pro: the preview does not show the account's own looks")
	}
	w.setPlan(two.id, "free")
	b := look()
	if strings.Contains(b, `<meta name="bookmeet-theme" content="dark">`) || strings.Contains(b, `<meta name="bookmeet-glass" content="90">`) {
		t.Error("Free: the preview shows stored Pro looks")
	}
	if !strings.Contains(b, `data-powered="big"`) {
		t.Error("Free: the preview lacks the bigger Powered by BookMeet")
	}
	if copyOnPage(t, b)["booking_title"] != "Hello" {
		t.Error("Free: welcome text (on both plans) not previewed")
	}
}
