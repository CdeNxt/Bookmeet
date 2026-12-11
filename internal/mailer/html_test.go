// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package mailer

import (
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/i18n"
)

// "Powered by BookMeet" in another language: the words translate, the name does not, and
// the plain-text part carries it too.
func TestPoweredBy_inGerman(t *testing.T) {
	d := sampleBookingData()
	d.Locale = i18n.Get("de")
	html := renderHTML(htmlConfirmOrg, d)
	if !strings.Contains(html, `Bereitgestellt von <a href="https://bookmeet.date"`) || !strings.Contains(html, `translate="no">BookMeet</a>`) {
		t.Errorf("German HTML email has no Bereitgestellt von BookMeet: %.300s", html)
	}
	if text := render(confirmOrgTmpl, d); !strings.HasSuffix(text, "Bereitgestellt von BookMeet: https://bookmeet.date\n") {
		t.Errorf("German plain-text email ends: %q", text[max(0, len(text)-120):])
	}
}

func sampleBookingData() BookingData {
	start := time.Date(2026, 6, 22, 21, 0, 0, 0, time.UTC) // 9am NZST
	return BookingData{
		BookingID:         "abc-123",
		EventTypeName:     "20-minute call",
		EventTypeSlug:     "intro",
		HostName:          "Wynne Pirini",
		HostEmail:         "host@example.com",
		OrganizerName:     "Alex Johnson",
		OrganizerEmail:    "alex@example.com",
		OrganizerTimezone: "Pacific/Auckland",
		StartAt:           start,
		EndAt:             start.Add(20 * time.Minute),
		PreviousStartAt:   start.AddDate(0, 0, -1),
		PreviousEndAt:     start.AddDate(0, 0, -1).Add(20 * time.Minute),
		ManageURL:         "https://booking.example.com/manage/tok",
		BaseURL:           "https://booking.example.com",
		BrandName:         "Orchestratr",
	}
}

// Every HTML template must render to non-empty output (renderHTML returns "" on
// any execution error, so empty means a broken template).
func TestRenderHTML_allTemplates(t *testing.T) {
	d := sampleBookingData()
	cases := map[string]string{
		"confirm-org":     renderHTML(htmlConfirmOrg, d),
		"confirm-host":    renderHTML(htmlConfirmHost, d),
		"cancel-org":      renderHTML(htmlCancelOrg, d),
		"cancel-host":     renderHTML(htmlCancelHost, d),
		"reschedule-org":  renderHTML(htmlRescheduleOrg, d),
		"reschedule-host": renderHTML(htmlRescheduleHost, d),
		"reminder-org":    renderHTML(htmlReminderOrg, d),
	}
	for name, out := range cases {
		if strings.TrimSpace(out) == "" {
			t.Errorf("%s: rendered empty HTML (template error)", name)
			continue
		}
		if !strings.Contains(out, "20-minute call") {
			t.Errorf("%s: missing event name", name)
		}
		// "Powered by BookMeet" in every email, to a plain address (spec step 2).
		// Pro (PoweredBig unset) gets the very small line (step 2b).
		if !strings.Contains(out, `data-powered="small"`) || !strings.Contains(out, `<a href="https://bookmeet.date" style="color:#3f3f46;font-weight:500;text-decoration:none;" translate="no">BookMeet</a>`) {
			t.Errorf("%s: no Powered by BookMeet link", name)
		}
		// No logo set → no logo header bar, and no repeated brand wordmark in body.
		if strings.Contains(out, "<img") {
			t.Errorf("%s: rendered a logo <img> with no LogoURL set", name)
		}
	}

	// Attendee confirmation must carry the calendar buttons and manage link.
	conf := cases["confirm-org"]
	if !strings.Contains(conf, "calendar.google.com") || !strings.Contains(conf, "outlook.office.com") {
		t.Error("confirm-org: missing add-to-calendar links")
	}
	if !strings.Contains(conf, "/manage/tok") {
		t.Error("confirm-org: missing manage link")
	}

	// With a logo, the header renders the image with the brand as alt text.
	d.LogoURL = "https://cdn.example.com/logo.png"
	withLogo := renderHTML(htmlConfirmOrg, d)
	if !strings.Contains(withLogo, `src="https://cdn.example.com/logo.png"`) {
		t.Error("confirm-org: logo image not rendered when LogoURL set")
	}
	if !strings.Contains(withLogo, `alt="Orchestratr"`) {
		t.Error("confirm-org: logo alt should be the brand name")
	}

	// With a banner, it renders full-width below the logo, with no border/padding.
	d.BannerURL = "https://cdn.example.com/banner.png"
	d.BannerOpacity = 60
	withBanner := renderHTML(htmlConfirmOrg, d)
	if !strings.Contains(withBanner, `src="https://cdn.example.com/banner.png"`) {
		t.Error("confirm-org: banner image not rendered when BannerURL set")
	}
	if !strings.Contains(withBanner, `opacity:0.6`) {
		t.Error("confirm-org: banner opacity not applied")
	}
	if strings.Index(withBanner, "cdn.example.com/logo.png") > strings.Index(withBanner, "cdn.example.com/banner.png") {
		t.Error("confirm-org: banner should render after the logo, not before")
	}
}

func TestBookingData_Brand(t *testing.T) {
	if got := (BookingData{}).Brand(); got != "Bookmeet" {
		t.Errorf("Brand() empty = %q; want Bookmeet", got)
	}
	if got := (BookingData{BrandName: "Acme"}).Brand(); got != "Acme" {
		t.Errorf("Brand() set = %q; want Acme", got)
	}
}
