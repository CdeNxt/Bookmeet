package orgs

import (
	"strings"
	"testing"
)

// "Powered by BookMeet" (SPEC-settings-entitlements, step 2): on every guest page of a
// hosted account, whatever hide_attribution says; pages under a secret address send no
// Referer, and the link carries nothing of the page.
func TestPoweredBy_onGuestPagesWithNoReferrer(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	w.call(two, "PATCH", "/v1/settings/branding", map[string]any{"hide_attribution": true})

	const link = `<a class="bm-powered" href="https://bookmeet.date" target="_blank" rel="noopener noreferrer">`
	for _, page := range []struct {
		name, path string
		secret     bool
	}{
		{"personal link", "/i/" + two.linkToken, true},
		{"manage", "/manage/" + two.manageToken, true},
	} {
		rec := w.do("GET", page.path, nil, nil)
		if rec.Code != 200 {
			t.Errorf("%s: %d", page.name, rec.Code)
			continue
		}
		body := rec.Body.String()
		if !strings.Contains(body, link) || !strings.Contains(body, `<span translate="no">BookMeet</span>`) {
			t.Errorf("%s: no Powered by BookMeet link with hide_attribution set", page.name)
		}
		if got := rec.Header().Get("Referrer-Policy"); page.secret && got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy %q; want no-referrer", page.name, got)
		}
	}
}
