package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// viewOf reads the saved view out of the list's answer.
func viewOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d - %s", rec.Code, rec.Body.String())
	}
	var out struct {
		View []string `json:"view"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out.View, ",")
}

// Which links a person sees is saved for that person, on the server: any browser they sign
// in from shows the same view, and another member's choice never changes it.
func TestPersonalLinksView_isSavedPerPerson(t *testing.T) {
	f := newChatFixture(t)
	if _, err := f.h.db.Exec(`INSERT INTO users (id, email, name, iana_timezone, is_admin) VALUES ('u-other', 'other@host.example', 'Other Member', 'UTC', 1)`); err != nil {
		t.Fatal(err)
	}
	// as is a second sign-in: the handler run for a given person, with no API key.
	as := func(id string, fn http.HandlerFunc, method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1/personal-links", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		fn(rec, req.WithContext(context.WithValue(req.Context(), ctxKeyUser, AuthUser{ID: id})))
		return rec
	}
	owner := f.link.UserID

	// Nobody has chosen yet: past links are out of the way.
	if got := viewOf(t, f.do(t, f.h.ListPersonalLinks, http.MethodGet, "/v1/personal-links", "")); got != "open,booked" {
		t.Fatalf("a new person's view is %q; want open,booked", got)
	}

	// The owner chooses on one browser (given in any order); it is there on another.
	rec := f.do(t, f.h.SetPersonalLinksView, http.MethodPut, "/v1/personal-links/view", `{"view":["past","booked"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `["booked","past"]`) {
		t.Fatalf("save a view: %d - %s", rec.Code, rec.Body.String())
	}
	if got := viewOf(t, as(owner, f.h.ListPersonalLinks, http.MethodGet, "")); got != "booked,past" {
		t.Errorf("the owner's second sign-in sees %q; want the saved booked,past", got)
	}

	// The other member still has the usual view, and their choice is theirs alone.
	if got := viewOf(t, as("u-other", f.h.ListPersonalLinks, http.MethodGet, "")); got != "open,booked" {
		t.Errorf("another member's view is %q after the owner chose; want open,booked", got)
	}
	if rec := as("u-other", f.h.SetPersonalLinksView, http.MethodPut, `{"view":["open","booked","past"]}`); rec.Code != http.StatusOK {
		t.Fatalf("the other member saves a view: %d - %s", rec.Code, rec.Body.String())
	}
	if got := viewOf(t, f.do(t, f.h.ListPersonalLinks, http.MethodGet, "/v1/personal-links", "")); got != "booked,past" {
		t.Errorf("the owner's view is %q after another member chose; want it untouched, booked,past", got)
	}
	if got := viewOf(t, as("u-other", f.h.ListPersonalLinks, http.MethodGet, "")); got != "open,booked,past" {
		t.Errorf("the other member's view is %q; want open,booked,past", got)
	}

	// Nothing chosen, or a word the page does not know, is refused and changes nothing.
	for _, body := range []string{`{"view":[]}`, `{"view":["open","everything"]}`, `{}`, `not json`} {
		if rec := f.do(t, f.h.SetPersonalLinksView, http.MethodPut, "/v1/personal-links/view", body); rec.Code != http.StatusBadRequest {
			t.Errorf("view %s: %d; want 400", body, rec.Code)
		}
	}
	if got := viewOf(t, f.do(t, f.h.ListPersonalLinks, http.MethodGet, "/v1/personal-links", "")); got != "booked,past" {
		t.Errorf("after refused saves the owner's view is %q; want booked,past", got)
	}
}

// A stored value the page does not understand can never empty the list.
func TestLinksViewOf(t *testing.T) {
	for stored, want := range map[string]string{
		"":                   "open,booked",
		"past":               "past",
		"past,open":          "open,past",
		"open,booked,past":   "open,booked,past",
		"nonsense":           "open,booked",
		" booked , nonsense": "booked",
		"past,past":          "past",
	} {
		if got := strings.Join(linksViewOf(stored), ","); got != want {
			t.Errorf("linksViewOf(%q) = %q; want %q", stored, got, want)
		}
	}
}
