package orgs

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/branding"
	"github.com/calnode/calnode/internal/mailer"
)

// Spec step 2b (J, 2026-12-10 15:08): "Powered by BookMeet" in two sizes, and the Pro looks
// a Free account may not change.

type guestPage struct{ name, path string }

func guestPages(tn *tenant) []guestPage {
	return []guestPage{
		{"booking", "/book/" + tn.slug},
		{"directory", "/u/" + tn.handle},
		{"personal link", "/i/" + tn.linkToken},
		{"manage", "/manage/" + tn.manageToken},
	}
}

// Free: the bigger line with the BookMeet mark. Pro: a very small line, no mark. Switching
// the plan changes every page at once, both ways, and neither size can be turned off.
func TestPoweredBy_twoSizes(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	w.call(two, "PATCH", "/v1/settings/branding", map[string]any{"hide_attribution": true})

	for _, round := range []string{"free", "pro", "free", "pro"} {
		w.setPlan(two.id, round)
		for _, p := range guestPages(two) {
			rec := w.do("GET", p.path, nil, nil)
			if rec.Code != 200 {
				t.Fatalf("%s, %s: %d", round, p.name, rec.Code)
			}
			body := rec.Body.String()
			big := strings.Contains(body, `data-powered="big"`)
			small := strings.Contains(body, `data-powered="small"`)
			mark := strings.Contains(body, `class="bm-mark"`)
			// The words are one flex item, so the link's gap can't split them (2b round 1).
			if !strings.Contains(body, `<span>Powered by <span translate="no">BookMeet</span></span></a>`) {
				t.Errorf("%s, %s: \"Powered by BookMeet\" is not one span", round, p.name)
			}
			switch round {
			case "free":
				if !big || small || !mark {
					t.Errorf("free, %s: big %v, small %v, mark %v; want the big line with the mark", p.name, big, small, mark)
				}
			case "pro":
				if big || !small || mark {
					t.Errorf("pro, %s: big %v, small %v, mark %v; want the small line, no mark", p.name, big, small, mark)
				}
			}
		}
		// The embed widget is told which size to draw.
		var pub map[string]any
		_ = json.Unmarshal(w.do("GET", "/v1/event-types/"+two.slug+"/public", nil, nil).Body.Bytes(), &pub)
		if got, want := pub["powered_big"], round == "free"; got != want {
			t.Errorf("%s: embed powered_big = %v, want %v", round, got, want)
		}
	}
}

// Guest emails follow the same two sizes. FreeLooks is what both senders (the handler and
// the reminder worker) apply on Free.
func TestPoweredBy_emailSizes(t *testing.T) {
	render := func(s branding.Settings) string {
		d := mailer.BookingData{BookingID: "b1", EventTypeName: "Intro", HostName: "Host", OrganizerName: "Guest",
			OrganizerEmail: "g@example.com", OrganizerTimezone: "UTC", BaseURL: "https://example.test"}
		s.ApplyTo(&d, "https://example.test")
		_, _, html, _ := mailer.RenderBody("confirmation", d)
		return html
	}
	pro := branding.Settings{BusinessName: "Bravo", EmailHeader: "off"}
	free := pro.FreeLooks()

	if html := render(free); !strings.Contains(html, `data-powered="big"`) ||
		!strings.Contains(html, `https://example.test/branding/bookmeet-mark.png`) ||
		!strings.Contains(html, `/branding/bookmeet-email-header.png`) {
		t.Errorf("Free email: want the big line with the mark and BookMeet's header")
	}
	if html := render(pro); !strings.Contains(html, `data-powered="small"`) || strings.Contains(html, "bookmeet-mark.png") ||
		strings.Contains(html, "bookmeet-email-header.png") {
		t.Errorf("Pro email: want the small line, no mark, and the account's own header setting (off)")
	}
}

// Looks set while Pro stay stored on Free but guests don't see them; they return on upgrade.
func TestProLooks_storedLooksDontShowOnFree(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	w.setPlan(two.id, "pro")
	w.call(two, "PATCH", "/v1/settings/branding", map[string]any{
		"business_name": "Bravo Studio", "public_theme": "dark", "glass_tint": 90,
		"booking_effect": "off", "cancel_effect": "off", "email_header": "off",
	})
	w.exec(two.id, `UPDATE server_settings SET banner_url = '/branding/banner?v=prooftest' WHERE id = 1`)

	look := func() (theme, glass, booked, banner bool) {
		body := w.do("GET", "/book/"+two.slug, nil, nil).Body.String()
		return strings.Contains(body, `<meta name="bookmeet-theme" content="dark">`),
			strings.Contains(body, `<meta name="bookmeet-glass" content="90">`),
			strings.Contains(body, `data-booked="off"`),
			strings.Contains(body, "banner?v=prooftest")
	}
	if th, gl, bk, bn := look(); !th || !gl || !bk || !bn {
		t.Fatalf("Pro: own looks not shown (theme %v, glass %v, effect %v, banner %v)", th, gl, bk, bn)
	}
	w.setPlan(two.id, "free")
	if th, gl, bk, bn := look(); th || gl || bk || bn {
		t.Errorf("Free: stored Pro looks show to guests (theme %v, glass %v, effect %v, banner %v)", th, gl, bk, bn)
	}
	if body := w.do("GET", "/book/"+two.slug, nil, nil).Body.String(); !strings.Contains(body, "Bravo Studio") {
		t.Error("Free: the business name (not a Pro look) is gone")
	}
	got := w.call(two, "GET", "/v1/settings/branding", nil)
	if got["public_theme"] != "dark" || got["glass_tint"] != float64(90) || got["pro_looks"] != false {
		t.Errorf("Free: the owner's settings lost what was stored, or say pro_looks: %v", got)
	}
	w.setPlan(two.id, "pro")
	if th, gl, bk, bn := look(); !th || !gl || !bk || !bn {
		t.Errorf("Pro again: own looks did not return (theme %v, glass %v, effect %v, banner %v)", th, gl, bk, bn)
	}
}

// A Free account is refused every Pro look, by API, and nothing is stored; it can still save
// its business name when the call carries the branding values unchanged, as the page sends.
func TestProLooks_freeIsRefusedByTheServer(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	w.setPlan(two.id, "free")
	before := w.call(two, "GET", "/v1/settings/branding", nil)

	for field, value := range map[string]any{
		"public_theme": "dark", "glass_tint": 10, "booking_effect": "off", "cancel_effect": "off",
		"email_header": "off", "logo_height": 48, "logo_opacity": 40, "banner_opacity": 50,
	} {
		rec := w.do("PATCH", "/v1/settings/branding", map[string]any{field: value}, asSession(two.session))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"pro_setting":"`+field+`"`) {
			t.Errorf("Free: PATCH %s = %d, want 403 naming it: %s", field, rec.Code, rec.Body)
		}
	}
	for _, kind := range []string{"logo", "banner"} {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, _ := mw.CreateFormFile(kind, kind+".png")
		_, _ = part.Write([]byte("\x89PNG\r\n\x1a\n"))
		_ = mw.Close()
		r := httptest.NewRequest("POST", "http://example.test/v1/settings/branding/"+kind, &body)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Cookie", asSession(two.session)["Cookie"])
		r.RemoteAddr = "10.200.0.1:4000"
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Errorf("Free: upload %s = %d, want 403: %s", kind, rec.Code, rec.Body)
		}
	}
	after := w.call(two, "GET", "/v1/settings/branding", nil)
	for _, k := range []string{"public_theme", "glass_tint", "booking_effect", "cancel_effect", "email_header", "logo_height", "logo_opacity", "banner_opacity", "logo_url", "banner_url"} {
		if before[k] != after[k] {
			t.Errorf("Free: %s changed from %v to %v after refusals", k, before[k], after[k])
		}
	}

	// The page's save: everything it loaded, the business name changed.
	page := map[string]any{}
	for _, k := range []string{"public_theme", "glass_tint", "booking_effect", "cancel_effect", "email_header",
		"logo_height", "logo_opacity", "banner_opacity", "privacy_url", "terms_url", "fallback_locale", "group_times", "public_copy"} {
		page[k] = before[k]
	}
	page["business_name"] = "Bravo Renamed"
	if rec := w.do("PATCH", "/v1/settings/branding", page, asSession(two.session)); rec.Code != http.StatusOK {
		t.Fatalf("Free: saving the business name with unchanged looks = %d: %s", rec.Code, rec.Body)
	}
	// And an API call with the business name alone.
	if rec := w.do("PATCH", "/v1/settings/branding", map[string]any{"business_name": "Bravo Again"}, asSession(two.session)); rec.Code != http.StatusOK {
		t.Fatalf("Free: saving the business name alone = %d: %s", rec.Code, rec.Body)
	}
	if got := w.call(two, "GET", "/v1/settings/branding", nil)["business_name"]; got != "Bravo Again" {
		t.Errorf("Free: business name = %v", got)
	}

	// Pro may change them.
	w.setPlan(two.id, "pro")
	if rec := w.do("PATCH", "/v1/settings/branding", map[string]any{"public_theme": "dark"}, asSession(two.session)); rec.Code != http.StatusOK {
		t.Errorf("Pro: PATCH public_theme = %d: %s", rec.Code, rec.Body)
	}
}
