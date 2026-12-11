package orgs

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/handler"
)

// betaForm is a filled-in form from a page written a minute ago.
func filledBeta(more map[string]any) map[string]any {
	f := map[string]any{"name": "Robin Example", "email": "robin@example.com", "ai": []string{"claude"},
		"current_tool": "Calendly", "t": handler.BetaStamp(time.Now().Add(-time.Minute)), "hp_extra": ""}
	for k, v := range more {
		f[k] = v
	}
	return f
}

func (w *world) beta(more map[string]any) *httptest.ResponseRecorder {
	w.t.Helper()
	return w.do(http.MethodPost, "/beta", filledBeta(more), nil)
}

type betaReply struct {
	Total   int            `json:"total"`
	Signups []betaRow      `json:"signups"`
	Counts  map[string]int `json:"counts"`
}

func (w *world) betaList() betaReply {
	w.t.Helper()
	rec := w.console("GET", "/v1/console/beta", nil)
	if rec.Code != http.StatusOK {
		w.t.Fatalf("beta list = %d %s", rec.Code, rec.Body)
	}
	var out betaReply
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		w.t.Fatal(err)
	}
	return out
}

func TestBeta_aSignupIsStoredAndARepeatUpdatesIt(t *testing.T) {
	w, _, _ := consoleWorld(t)
	if rec := w.beta(map[string]any{"email": " Robin@Example.COM ", "ai": []string{"copilot", "nonsense", "claude", "claude", "grok"}}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("signup = %d %s", rec.Code, rec.Body)
	}
	first := w.betaList()
	if first.Total != 1 || first.Signups[0].Email != "robin@example.com" || first.Signups[0].Name != "Robin Example" ||
		first.Signups[0].CurrentTool != "Calendly" {
		t.Fatalf("stored: %+v", first)
	}
	// Several choices, in the form's order, once each; what is not on the list is dropped.
	if want := []string{"Claude", "Grok", "Microsoft Copilot"}; !slices.Equal(first.Signups[0].AI, want) {
		t.Errorf("assistants = %v, want %v", first.Signups[0].AI, want)
	}
	if rec := w.beta(map[string]any{"name": "Robin Again", "email": "robin@example.com", "ai": []string{}, "current_tool": ""}); rec.Code != http.StatusOK {
		t.Fatalf("repeat = %d %s", rec.Code, rec.Body)
	}
	again := w.betaList()
	if again.Total != 1 || again.Signups[0].Name != "Robin Again" || len(again.Signups[0].AI) != 0 ||
		again.Signups[0].CreatedAt != first.Signups[0].CreatedAt {
		t.Errorf("after a repeat: %+v", again)
	}
	if rec := w.beta(map[string]any{"email": "second@example.com"}); rec.Code != http.StatusOK {
		t.Fatalf("second = %d", rec.Code)
	}
	// A queue: oldest first.
	if got := w.betaList(); got.Total != 2 || got.Signups[1].Email != "second@example.com" {
		t.Errorf("oldest first: %+v", got)
	}
}

func TestBeta_refused(t *testing.T) {
	w, _, _ := consoleWorld(t)
	for name, c := range map[string]struct {
		more map[string]any
		want int
	}{
		"the hidden field filled": {map[string]any{"hp_extra": "http://spam.example"}, 400},
		"no at sign":              {map[string]any{"email": "robin.example.com"}, 400},
		"no domain ending":        {map[string]any{"email": "robin@localhost"}, 400},
		"a name with the address": {map[string]any{"email": "Robin <robin@example.com>"}, 400},
		"no name":                 {map[string]any{"name": "  "}, 400},
		"sent at once":            {map[string]any{"t": handler.BetaStamp(time.Now())}, 409},
		"a made-up time":          {map[string]any{"t": "1700000000.abcdef"}, 409},
		"a page from months ago":  {map[string]any{"t": handler.BetaStamp(time.Now().Add(-60 * 24 * time.Hour))}, 409},
	} {
		if rec := w.beta(c.more); rec.Code != c.want {
			t.Errorf("%s = %d %s, want %d", name, rec.Code, rec.Body, c.want)
		}
	}
	for name, headers := range map[string]map[string]string{
		"another site's page":  {"Origin": "https://elsewhere.example"},
		"a cross-site request": {"Sec-Fetch-Site": "cross-site"},
	} {
		if rec := w.do(http.MethodPost, "/beta", filledBeta(nil), headers); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", name, rec.Code)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM beta_signups`); n != 0 {
		t.Errorf("%d rows stored by refused requests", n)
	}
	// And one address cannot go on trying: ten, then no more. (w.do gives every request its
	// own address, so these are sent by hand from one.)
	for i := 1; i <= betaPerAddress+1; i++ {
		r := httptest.NewRequest(http.MethodPost, "http://example.test/beta", strings.NewReader(`{}`))
		r.RemoteAddr = "203.0.113.9:4000"
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, r)
		if limited := rec.Code == http.StatusTooManyRequests; limited != (i > betaPerAddress) {
			t.Errorf("try %d from one address = %d", i, rec.Code)
		}
	}
}

// Without a script the browser posts the form and is sent back to the homepage.
func TestBeta_theFormWorksWithoutAScript(t *testing.T) {
	w, _, _ := consoleWorld(t)
	post := func(v url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, w.cfg.BaseURL+"/beta", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", w.cfg.BaseURL)
		rec := httptest.NewRecorder()
		w.m.Handler().ServeHTTP(rec, r)
		return rec
	}
	form := url.Values{"name": {"Sam"}, "email": {"sam@example.com"}, "ai": {"gemini", "muse"},
		"t": {handler.BetaStamp(time.Now().Add(-time.Minute))}}
	if rec := post(form); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?beta=ok#beta" {
		t.Fatalf("form = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if got := w.betaList(); got.Total != 1 || !slices.Equal(got.Signups[0].AI, []string{"Gemini", "Muse"}) {
		t.Errorf("stored: %+v", got)
	}
	form.Set("email", "nope")
	if rec := post(form); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?beta=check#beta" {
		t.Errorf("a bad form = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if page := w.do(http.MethodGet, "/?beta=ok", nil, nil); !strings.Contains(page.Body.String(), "You're on the list.") ||
		strings.Contains(page.Body.String(), `id="beta-form" method`) {
		t.Error("the homepage does not confirm a signup sent without a script")
	}
}

func TestBeta_onlyTheConsoleReadsTheList(t *testing.T) {
	w, one, _ := consoleWorld(t)
	if rec := w.beta(nil); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// Not on the public listener, for anyone.
	for _, headers := range []map[string]string{nil, asSession(one.session), asKey(one.apiKey), asLogin(operatorLogin, ownPage)} {
		for _, path := range []string{"/v1/console/beta", "/v1/console/beta.csv", "/beta"} {
			rec := w.do(http.MethodGet, path, nil, headers)
			if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "robin@example.com") {
				t.Errorf("public GET %s = %d %s", path, rec.Code, rec.Body)
			}
		}
	}
	// At the console's door: not a stranger, and not staff without both boxes.
	for _, path := range []string{"/v1/console/beta", "/v1/console/beta.csv"} {
		if got := w.status("stranger@example.com", "GET", path); got != http.StatusNotFound {
			t.Errorf("a stranger: %s = %d, want 404", path, got)
		}
	}
	id := w.addStaff("tess@example.com", 0, permBetaView)
	for _, path := range []string{"/v1/console/beta", "/v1/console/beta.csv"} {
		if got := w.status("tess@example.com", "GET", path); got != http.StatusForbidden {
			t.Errorf("without contact details: %s = %d, want 403", path, got)
		}
	}
	w.editStaff(id, 0, ticks(true, permBetaView, permContactsView))
	if got := w.status("tess@example.com", "GET", "/v1/console/beta"); got != http.StatusOK {
		t.Errorf("with both boxes = %d, want 200", got)
	}
}

func TestBeta_csv(t *testing.T) {
	w, _, _ := consoleWorld(t)
	if rec := w.beta(map[string]any{"name": `=HYPERLINK("x")`, "ai": []string{"chatgpt", "other"}, "current_tool": "Cal, and a \"diary\""}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rec := w.console("GET", "/v1/console/beta.csv", nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("csv = %d %v", rec.Code, rec.Header())
	}
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %v (%v)", rows, err)
	}
	want := []string{`'=HYPERLINK("x")`, "robin@example.com", "ChatGPT; Other", `Cal, and a "diary"`}
	if !slices.Equal(rows[1][:4], want) {
		t.Errorf("row = %q, want %q", rows[1][:4], want)
	}
}
