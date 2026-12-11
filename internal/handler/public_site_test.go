package handler_test

// The public pages (public_site.go). Google's and Zoom's reviewers read them signed out and
// may not run scripts, so these tests read the HTML as it is sent.

import (
	"crypto/sha256"
	"encoding/base64"
	htmlpkg "html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/handler"
)

func sitePages() map[string]http.HandlerFunc {
	h := new(handler.Handler) // the pages need no database and no settings
	return map[string]http.HandlerFunc{"/": h.HomePage, "/your-data": h.YourDataPage, "/privacy": h.PrivacyPage, "/terms": h.TermsPage}
}

func siteGet(t *testing.T, path string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	sitePages()[path](rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s signed out = %d, want 200", path, rec.Code)
	}
	return rec, rec.Body.String()
}

var (
	siteStyleElement  = regexp.MustCompile(`(?s)<style>(.*?)</style>`)
	siteScriptElement = regexp.MustCompile(`(?s)<script>(.*?)</script>`)
	siteDrawing       = regexp.MustCompile(`(?s)<svg.*?</svg>|<script.*?</script>|<template.*?</template>`)
	siteTag           = regexp.MustCompile(`<[^>]*>`)
	siteSpaceBefore   = regexp.MustCompile(` ([.,;:)])`)
)

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// siteWords is what a reader sees: no markup, one space between words.
func siteWords(page string) string {
	if i := strings.Index(page, "<body>"); i >= 0 {
		page = page[i:]
	}
	page = siteDrawing.ReplaceAllString(page, "")
	words := strings.Join(strings.Fields(htmlpkg.UnescapeString(siteTag.ReplaceAllString(page, " "))), " ")
	return siteSpaceBefore.ReplaceAllString(words, "$1")
}

func TestPublicSite_headersAndNothingFromElsewhere(t *testing.T) {
	for path := range sitePages() {
		rec, body := siteGet(t, path)
		h := rec.Header()
		if got := h.Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("%s Content-Type = %q", path, got)
		}
		if got := h.Get("Cache-Control"); got != "public, max-age=300" {
			t.Errorf("%s Cache-Control = %q", path, got)
		}
		if got := h.Get("Content-Length"); got != strconv.Itoa(rec.Body.Len()) {
			t.Errorf("%s Content-Length = %q for %d bytes", path, got, rec.Body.Len())
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s sets a cookie", path)
		}
		policy := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'"} {
			if !strings.Contains(policy, want) {
				t.Errorf("%s policy lacks %q: %s", path, want, policy)
			}
		}
		if want := map[bool]string{true: "form-action 'self'", false: "form-action 'none'"}[path == "/"]; !strings.Contains(policy, want) {
			t.Errorf("%s policy lacks %q: %s", path, want, policy)
		}
		if strings.Contains(policy, "unsafe-") || strings.Contains(policy, "http") {
			t.Errorf("%s policy is loose: %s", path, policy)
		}
		// The one stylesheet is the one the policy names, or the page arrives unstyled.
		styles := siteStyleElement.FindAllStringSubmatch(body, -1)
		if len(styles) != 1 {
			t.Fatalf("%s has %d stylesheets", path, len(styles))
		}
		sum := sha256.Sum256([]byte(styles[0][1]))
		if !strings.Contains(policy, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
			t.Errorf("%s: the stylesheet is not the one the policy allows", path)
		}
		// Scripts: none, but for the homepage's one (named by its hash) and its data block.
		scripts := siteScriptElement.FindAllStringSubmatch(body, -1)
		if path == "/" {
			if len(scripts) != 1 || !strings.Contains(policy, "'sha256-"+hashOf(scripts[0][1])+"'") {
				t.Errorf("/ has %d scripts, or one the policy does not allow", len(scripts))
			}
		} else if strings.Contains(body, "<script") {
			t.Errorf("%s has a script", path)
		}
		// Every src is written into the page: nothing is fetched.
		for _, src := range regexp.MustCompile(` src="([^"]*)"`).FindAllStringSubmatch(body, -1) {
			if path != "/" || !strings.HasPrefix(src[1], "data:image/") {
				t.Errorf("%s loads %.60q", path, src[1])
			}
		}
		for _, banned := range []string{"<script src", " style=", "url(", "@import", `<link rel="stylesheet"`, "fonts.googleapis", "noindex", "review-layer", "TEST PAGE"} {
			if strings.Contains(body, banned) {
				t.Errorf("%s contains %q", path, banned)
			}
		}
		// Every <link> is to this server. (An <a> may lead elsewhere: that is not a request.)
		// A canonical address is a statement about the page, not something it loads.
		for _, l := range regexp.MustCompile(`<link [^>]*href="([^"]*)"`).FindAllStringSubmatch(
			strings.ReplaceAll(body, `<link rel="canonical" href="https://bookmeet.date/">`, ""), -1) {
			if !strings.HasPrefix(l[1], "/") || strings.HasPrefix(l[1], "//") {
				t.Errorf("%s loads %q", path, l[1])
			}
		}
	}
}

func TestPublicSite_footerAndLogIn(t *testing.T) {
	for path := range sitePages() {
		_, body := siteGet(t, path)
		start := strings.Index(body, "<footer")
		if start < 0 {
			t.Fatalf("%s has no footer", path)
		}
		// The footer alone: the homepage's script follows it.
		foot := body[start:strings.Index(body, "</footer>")]
		for _, want := range []string{
			"BookMeet is run by Tokamak Labs.",
			`href="/your-data"`, `href="/privacy"`, `href="/terms"`, `href="/admin/"`,
			`href="mailto:support@bookmeet.date"`,
			"© " + strconv.Itoa(time.Now().Year()) + " Tokamak Labs",
		} {
			if !strings.Contains(foot, want) {
				t.Errorf("%s footer lacks %q", path, want)
			}
		}
		if strings.Contains(foot, "·") {
			t.Errorf("%s footer joins its links with dots", path)
		}
		// Pages that do not exist yet are not linked.
		for _, absent := range []string{`href="/support`, `href="/help`, `href="/subprocessors`} {
			if strings.Contains(body, absent) {
				t.Errorf("%s links to a page that is not built: %q", path, absent)
			}
		}
		if !strings.Contains(body[:start], `class="head-login" href="/admin/"`) {
			t.Errorf("%s header has no Log in link to /admin/", path)
		}
		// The eyebrow label belongs to the homepage's hero and nowhere else.
		if got, want := strings.Count(body, `class="eyebrow"`), map[bool]int{true: 1, false: 0}[path == "/"]; got != want {
			t.Errorf("%s has %d eyebrow labels, want %d", path, got, want)
		}
	}
}

func TestPublicSite_homepage(t *testing.T) {
	_, body := siteGet(t, "/")
	words := siteWords(body)
	// In the order a reader meets them.
	rest := words
	for _, want := range []string{
		"Stop showing everyone every free hour.",
		"Join the beta",
		"Let your AI schedule. Keep control.",
		"Choose what they see. Know when they open it.",
		"Still want a booking page? You've got one.",
		"Simple pricing.",
		"$12 per user per month, billed monthly",
		"or $10 per user per month, billed yearly",
		"Join the beta.",
		"Which AI assistants do you use? Choose all that apply.",
		"Claude", "ChatGPT", "Gemini", "Grok", "Muse", "Microsoft Copilot", "Other",
		"Signup details are used only to contact you about the beta, and you can ask us to delete them.",
		"Questions",
		"BookMeet uses your Google Calendar to see when you're busy and add the meetings it books. It sends booking emails from your Gmail only if you switch that on.",
		"Your data", "Privacy",
		"BookMeet is run by Tokamak Labs.",
	} {
		i := strings.Index(rest, want)
		if i < 0 {
			t.Fatalf("the homepage lacks, or has out of order, %q\n%s", want, words)
		}
		rest = rest[i+len(want):]
	}
	for _, want := range []string{
		`<form class="beta-form" id="beta-form" method="post" action="/beta">`,
		`name="hp_extra"`, `name="t" value="`,
		`<meta property="og:image" content="https://bookmeet.date/og-card.png">`,
		`<meta property="og:title" content="BookMeet: Stop showing everyone every free hour.">`,
		`<meta name="twitter:title" content="BookMeet: Stop showing everyone every free hour.">`,
		`"price":"12"`, `"email":"support@bookmeet.date"`,
		"bookmeet.date/u/alexmorgan",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the homepage lacks %q", want)
		}
	}
	for _, gone := range []string{"Request an invite", "Jason Stuckey"} {
		if strings.Contains(body, gone) {
			t.Errorf("the homepage still says %q", gone)
		}
	}
	if strings.Contains(words, "You're on the list") {
		t.Error("the homepage confirms a signup nobody sent")
	}
}

// A finger that lands on a demo to scroll the page once paused it: the hero chat stopped short
// of its first card on a phone (1.58.1). Only a click or keyboard focus may hold a demo.
func TestPublicSite_scrollingNeverPausesADemo(t *testing.T) {
	_, body := siteGet(t, "/")
	for _, listener := range []string{"pointerdown", "pointerup", "touchstart", "touchmove", "touchend", "mousedown"} {
		if strings.Contains(body, listener) {
			t.Errorf("the homepage listens for %s, which a scrolling finger sets off", listener)
		}
	}
}

func TestPublicSite_yourData(t *testing.T) {
	_, body := siteGet(t, "/your-data")
	words := siteWords(body)
	rest := words
	for _, want := range []string{
		"Your data",
		"BookMeet asks to connect your Google Calendar so it can see when you're busy and add the meetings it books.",
		"If you switch on sending from your Gmail, BookMeet sends your booking emails from your address. It never reads your mail.",
		"We don't sell your data, use it for ads, or let anyone train AI models on it.",
		"Read our Privacy page.",
	} {
		i := strings.Index(rest, want)
		if i < 0 {
			t.Fatalf("/your-data lacks, or has out of order, %q\n%s", want, words)
		}
		rest = rest[i+len(want):]
	}
	if !strings.Contains(body, `<a href="/privacy">Read our Privacy page</a>`) {
		t.Error("the Privacy page link is not on the same origin")
	}
}

func TestPublicSite_privacy(t *testing.T) {
	_, body := siteGet(t, "/privacy")
	words := siteWords(body)
	for _, want := range []string{
		"BookMeet's use and transfer to any other app of information received from Google APIs will adhere to the Google API Services User Data Policy, including the Limited Use requirements.",
		"Tokamak Labs", "support@bookmeet.date",
		"Last updated: 10 December 2026",
		"Signup details are used only to contact you about the beta, and you can ask us to delete them.",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("privacy lacks %q", want)
		}
	}
	for _, want := range []string{
		`<a href="https://developers.google.com/terms/api-services-user-data-policy">Google API Services User Data Policy</a>`,
		`<h1 id="privacy-at-bookmeet">`,
		`<h2 id="google-user-data">`,
		`<h2 id="your-choices-and-rights">`,
		`<table>`,
		`<td data-label="When we ask">`,
		`<td data-label="What we do with it">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("privacy lacks %q", want)
		}
	}
}

func TestPublicSite_terms(t *testing.T) {
	_, body := siteGet(t, "/terms")
	words := siteWords(body)
	for _, want := range []string{
		"Tokamak Labs", "support@bookmeet.date", "JAMS",
		"BUT NOT MORE THAN US$100 AND NOT LESS THAN US$1. IF YOU PAID US NOTHING IN THOSE 12 MONTHS, INCLUDING AS A FREE USER OR A GUEST, IT IS LIMITED TO US$1.",
		"Last updated: 8 December 2026",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("terms lack %q", want)
		}
	}
	for _, want := range []string{
		`<h1 id="bookmeet-terms-of-service">`,
		`<h2 id="disputes-and-arbitration">`,
		`<a href="/privacy">Privacy page</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("terms lack %q", want)
		}
	}
}

// Google Contacts is not offered (owner's decision, J 2026-12-08): neither legal page names it,
// while Gmail sending, which is built, stays on the privacy page.
func TestPublicSite_noGoogleContacts(t *testing.T) {
	for _, path := range []string{"/privacy", "/terms"} {
		_, body := siteGet(t, path)
		words := siteWords(body)
		for _, gone := range []string{"Contacts", "contacts.readonly", "synced contacts", "your contacts", "contacts sync", "know your contacts"} {
			if strings.Contains(words, gone) || strings.Contains(body, gone) {
				t.Errorf("%s still mentions %q", path, gone)
			}
		}
	}
	_, body := siteGet(t, "/privacy")
	words := siteWords(body)
	for _, want := range []string{
		"Gmail: send only",
		"gmail.send",
		"Send from my Gmail",
		"Gmail sending, Google Meet links",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("privacy lost the Gmail sending line %q", want)
		}
	}
}

// No postal address anywhere (the owner's decision): the state alone is not one.
func TestPublicSite_noPostalAddress(t *testing.T) {
	address := regexp.MustCompile(`(?i)\b\d{1,6}\s+(\w+\.?\s+){0,3}(street|st\.|avenue|ave\b|road|rd\.|boulevard|blvd|drive|lane|court|suite|way\b)|p\.?\s?o\.?\s+box|\b(california|CA)\s+\d{5}\b`)
	for path := range sitePages() {
		_, body := siteGet(t, path)
		if found := address.FindString(siteWords(body)); found != "" {
			t.Errorf("%s looks to carry a postal address: %q", path, found)
		}
	}
}
