package orgs

import (
	"strings"
	"testing"
)

// The account's own logo shows to guests only on Pro. On Free it is kept, the owner still
// sees it in settings, and it returns on upgrade.
func TestPoweredBy_ownLogoOnlyOnPro(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	const logo = "/branding/logo?v=prooftest"
	if _, err := w.org(two.id).db.Exec(`UPDATE server_settings SET logo_url = ? WHERE id = 1`, logo); err != nil {
		t.Fatal(err)
	}
	shows := func() bool {
		rec := w.do("GET", "/i/"+two.linkToken, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("link page: %d", rec.Code)
		}
		return strings.Contains(rec.Body.String(), "v=prooftest")
	}
	w.setPlan(two.id, "free")
	if shows() {
		t.Error("Free: the account's own logo shows to guests")
	}
	if got := w.call(two, "GET", "/v1/settings/branding", nil)["logo_url"]; got == nil || !strings.Contains(got.(string), "v=prooftest") {
		t.Errorf("Free: the owner's settings lost the logo: %v", got)
	}
	w.setPlan(two.id, "pro")
	if !shows() {
		t.Error("Pro: the account's own logo does not show")
	}
}

// "Powered by BookMeet" (SPEC-settings-entitlements, step 2): on every guest page of a
// hosted account, whatever hide_attribution says; pages under a secret address send no
// Referer, and the link carries nothing of the page.
func TestPoweredBy_onGuestPagesWithNoReferrer(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	w.call(two, "PATCH", "/v1/settings/branding", map[string]any{"hide_attribution": true})

	// Either size (step 2b): the same plain address either way.
	const link = `href="https://bookmeet.date" target="_blank" rel="noopener noreferrer">`
	for _, p := range []string{"free", "pro"} {
		w.setPlan(two.id, p)
		for _, page := range []struct {
			name, path string
			secret     bool
		}{
			{"booking", "/book/" + two.slug, false},
			{"directory", "/u/" + two.handle, false},
			{"personal link", "/i/" + two.linkToken, true},
			{"manage", "/manage/" + two.manageToken, true},
		} {
			rec := w.do("GET", page.path, nil, nil)
			if rec.Code != 200 {
				t.Errorf("%s, %s: %d", p, page.name, rec.Code)
				continue
			}
			body := rec.Body.String()
			if !strings.Contains(body, `<a class="bm-powered bm-powered-`) || !strings.Contains(body, link) || !strings.Contains(body, `<span translate="no">BookMeet</span>`) {
				t.Errorf("%s, %s: no Powered by BookMeet link with hide_attribution set", p, page.name)
			}
			if got := rec.Header().Get("Referrer-Policy"); page.secret && got != "no-referrer" {
				t.Errorf("%s, %s: Referrer-Policy %q; want no-referrer", p, page.name, got)
			}
		}
	}
}
