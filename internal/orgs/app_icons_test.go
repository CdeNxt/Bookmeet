package orgs

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	pathpkg "path"
	"regexp"
	"strings"
	"testing"
)

// The tab icons, the home-screen icons and the web app manifest are fetched by the
// browser itself, often without the session, so every one must answer anyone: 200, the
// right content type, no cookie. They go through the real router with two organisations.
// None has a route of its own: /favicon.ico is the route that was always there, and the
// rest are the admin's static files under the existing "/admin/" rule.
func TestAppIconsAndManifestAreServedToAnyone(t *testing.T) {
	w := newWorld(t)

	get := func(p, wantType string) []byte {
		t.Helper()
		rec := w.do(http.MethodGet, p, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d; want 200 with no session", p, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != wantType {
			t.Errorf("GET %s Content-Type = %q; want %q", p, got, wantType)
		}
		return rec.Body.Bytes()
	}
	pngOfSize := func(p string, size int) {
		t.Helper()
		cfg, err := png.DecodeConfig(bytes.NewReader(get(p, "image/png")))
		if err != nil {
			t.Fatalf("%s is not a PNG: %v", p, err)
		}
		if cfg.Width != size || cfg.Height != size {
			t.Errorf("%s is %dx%d; want %dx%d", p, cfg.Width, cfg.Height, size, size)
		}
	}

	for _, p := range []string{"/favicon.ico", "/admin/favicon.ico"} {
		ico := get(p, "image/x-icon")
		if !bytes.HasPrefix(ico, []byte{0, 0, 1, 0}) {
			t.Errorf("%s is not an .ico file", p)
		}
	}
	get("/favicon.svg", "image/svg+xml")
	get("/admin/favicon.svg", "image/svg+xml")
	pngOfSize("/admin/icons/favicon-16.png", 16)
	pngOfSize("/admin/icons/favicon-32.png", 32)
	pngOfSize("/admin/icons/favicon-48.png", 48)
	pngOfSize("/admin/icons/apple-touch-icon.png", 180)

	const manifestPath = "/admin/manifest.webmanifest"
	var m struct {
		Name      string `json:"name"`
		ShortName string `json:"short_name"`
		StartURL  string `json:"start_url"`
		Scope     string `json:"scope"`
		Display   string `json:"display"`
		Theme     string `json:"theme_color"`
		Back      string `json:"background_color"`
		Icons     []struct {
			Src, Sizes, Type, Purpose string
		} `json:"icons"`
	}
	if err := json.Unmarshal(get(manifestPath, "application/manifest+json"), &m); err != nil {
		t.Fatalf("manifest does not parse: %v", err)
	}
	if m.Name != "BookMeet" || m.ShortName != "BookMeet" || m.StartURL != "/admin/" ||
		m.Scope != "/admin/" || m.Display != "standalone" || m.Theme == "" || m.Back == "" {
		t.Errorf("manifest = %+v", m)
	}
	sizes := map[string]bool{}
	maskable := false
	for _, ic := range m.Icons {
		if ic.Type != "image/png" {
			t.Errorf("icon %s has type %q", ic.Src, ic.Type)
		}
		var n int
		switch ic.Sizes {
		case "192x192":
			n = 192
		case "512x512":
			n = 512
		default:
			t.Errorf("icon %s has sizes %q", ic.Src, ic.Sizes)
			continue
		}
		// A src is relative to the manifest's own address, as the browser reads it.
		pngOfSize(pathpkg.Join(pathpkg.Dir(manifestPath), ic.Src), n)
		sizes[ic.Sizes+" "+ic.Purpose] = true
		maskable = maskable || ic.Purpose == "maskable"
	}
	for _, want := range []string{"192x192 any", "512x512 any"} {
		if !sizes[want] {
			t.Errorf("manifest has no %q icon", want)
		}
	}
	if !maskable {
		t.Error("manifest has no maskable icon: Android would crop the logo")
	}

	// The pages name them, and every address they name answers.
	href := regexp.MustCompile(`<link rel="(icon|apple-touch-icon|manifest)"[^>]*href="([^"]+)"`)
	pages := map[string][]string{
		"/admin/":                             {"icon", "apple-touch-icon", "manifest"},
		"/book/" + w.tenants[1].slug:          {"icon", "apple-touch-icon"},
		"/book/" + w.tenants[2].slug:          {"icon", "apple-touch-icon"},
		"/u/" + w.tenants[2].handle:           {"icon", "apple-touch-icon"},
		"/manage/" + w.tenants[2].manageToken: {"icon", "apple-touch-icon"},
	}
	for page, want := range pages {
		rec := w.do(http.MethodGet, page, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", page, rec.Code)
		}
		html := rec.Body.String()
		seen := map[string]bool{}
		for _, l := range href.FindAllStringSubmatch(html, -1) {
			seen[l[1]] = true
			if r := w.do(http.MethodGet, l[2], nil, nil); r.Code != http.StatusOK {
				t.Errorf("%s links %s, which answers %d", page, l[2], r.Code)
			}
		}
		for _, rel := range want {
			if !seen[rel] {
				t.Errorf("%s has no <link rel=%q>", page, rel)
			}
		}
		if strings.HasPrefix(page, "/admin") && !strings.Contains(html, `name="apple-mobile-web-app-title" content="BookMeet"`) {
			t.Errorf("%s does not name the home-screen app BookMeet", page)
		}
		if !strings.HasPrefix(page, "/admin") && strings.Contains(html, `rel="manifest"`) {
			t.Errorf("%s offers a manifest: only the admin installs as an app", page)
		}
	}
}
