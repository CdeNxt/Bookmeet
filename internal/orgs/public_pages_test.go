package orgs

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// publicPages are BookMeet's own pages: public and data-free. They belong to the service,
// not to an organisation.
var publicPages = []string{"/", "/your-data", "/privacy", "/terms"}

// The homepage's beta form carries the signed time it was written: the one thing that may
// differ between two answers, and it is about nobody.
var formStamp = regexp.MustCompile(`name="t" value="[0-9]+\.[0-9a-f]+"`)

func unstamped(body string) string { return formStamp.ReplaceAllString(body, `name="t"`) }

// Through the real router with two organisations: the same page for a stranger and for
// anyone signed in to either, with no cookie and nothing of anyone's.
func TestPublicPagesAreTheSameForEveryoneAndHoldNoData(t *testing.T) {
	w := newWorld(t)
	for _, path := range publicPages {
		stranger := w.do(http.MethodGet, path, nil, nil)
		if stranger.Code != http.StatusOK || !strings.HasPrefix(stranger.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("GET %s signed out = %d %q", path, stranger.Code, stranger.Header().Get("Content-Type"))
		}
		for _, tn := range w.tenants {
			if strings.Contains(stranger.Body.String(), tn.secret) {
				t.Errorf("GET %s shows %s data", path, tn.tag)
			}
			session, key := w.signIn(tn)
			for _, headers := range []map[string]string{asSession(session), asKey(key)} {
				rec := w.do(http.MethodGet, path, nil, headers)
				if rec.Code != http.StatusOK || unstamped(rec.Body.String()) != unstamped(stranger.Body.String()) {
					t.Errorf("GET %s differs for %s: %d", path, tn.tag, rec.Code)
				}
				if len(rec.Result().Cookies()) != 0 {
					t.Errorf("GET %s sets a cookie", path)
				}
			}
		}
		if head := w.do(http.MethodHead, path, nil, nil); head.Code != http.StatusOK ||
			head.Header().Get("Content-Length") != stranger.Header().Get("Content-Length") {
			t.Errorf("HEAD %s = %d, length %q", path, head.Code, head.Header().Get("Content-Length"))
		}
	}
}

func TestPublicPagesLeaveEveryOtherAddressAsItWas(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		path     string
		code     int
		location string
	}{
		{"/admin/", http.StatusOK, ""},
		{"/admin", http.StatusMovedPermanently, "/admin/"},
		{"/privacy/", http.StatusMovedPermanently, "/privacy"},
		{"/terms/", http.StatusMovedPermanently, "/terms"},
		{"/your-data/", http.StatusMovedPermanently, "/your-data"},
		{"/og-card.png", http.StatusOK, ""},
		{"/beta", http.StatusSeeOther, "/#beta"},
		{"/nothing-here", http.StatusNotFound, ""},
		{"/privacy.html", http.StatusNotFound, ""},
		{"/privacy/more", http.StatusNotFound, ""},
		{"/support", http.StatusNotFound, ""},
		{"/help", http.StatusNotFound, ""},
	} {
		rec := w.do(http.MethodGet, c.path, nil, nil)
		if rec.Code != c.code || rec.Header().Get("Location") != c.location {
			t.Errorf("GET %s = %d to %q, want %d to %q", c.path, rec.Code, rec.Header().Get("Location"), c.code, c.location)
		}
	}
}
