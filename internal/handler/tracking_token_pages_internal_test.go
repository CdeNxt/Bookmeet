package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A page whose address is itself a secret loads no Google tag and no custom head HTML:
// either would send the address, and with it the personal link or the booking's cancel and
// reschedule key, to a third party. The ordinary public booking page keeps its tracking.
// (Review note 17.3.)
func TestTracking_notOnPagesWhoseAddressIsASecret(t *testing.T) {
	f := newLinkPageFixture(t, true)
	const headMark = "head-html-from-settings"
	if _, err := f.h.db.Exec(`UPDATE server_settings SET gtm_container_id = 'GTM-TEST123', ga4_measurement_id = 'G-TEST123',
		head_html = '<script>/* ` + headMark + ` */</script>', datalayer_enabled = 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	tracked := []string{"GTM-TEST123", "G-TEST123", headMark, "googletagmanager.com", `id="cookie-banner"`}
	check := func(what string, rec *httptest.ResponseRecorder, want bool) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d - %.200s", what, rec.Code, rec.Body.String())
		}
		for _, mark := range tracked {
			if has := strings.Contains(rec.Body.String(), mark); has != want {
				t.Errorf("%s: page contains %q = %v, want %v", what, mark, has, want)
			}
		}
	}

	// The ordinary booking page is tracked, so the settings above are really in force.
	req := httptest.NewRequest(http.MethodGet, "/book/intro", nil)
	req.SetPathValue("slug", "intro")
	rec := httptest.NewRecorder()
	f.h.BookPage(rec, req)
	check("the public booking page", rec, true)

	// A personal link: its picker and one meeting type's page.
	check("a personal link", f.call(f.h.LinkPage, http.MethodGet, "", nil), false)
	check("a personal link, one meeting type", f.call(f.h.LinkTypePage, http.MethodGet, "", map[string]string{"slug": "deep"}), false)

	// A booking made on it, on the link's own manage page; then the link's notice page,
	// which is what the link shows once it is booked.
	id := f.bookedID(t, f.book("intro", f.at(17, 0)))
	check("a personal link's booking", f.call(f.h.LinkManagePage, http.MethodGet, "", map[string]string{"key": f.key(t, id)}), false)
	check("a personal link that is booked", f.call(f.h.LinkPage, http.MethodGet, "", nil), false)

	// An ordinary booking's manage page: its address carries the cancel and reschedule key.
	plain, _ := f.inviteFixture.book(t, "intro")
	key := f.key(t, plain)
	req = httptest.NewRequest(http.MethodGet, "/manage/"+key, nil)
	req.SetPathValue("token", key)
	rec = httptest.NewRecorder()
	f.h.ManagePage(rec, req)
	check("a booking's manage page", rec, false)
}
