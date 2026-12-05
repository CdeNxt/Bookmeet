package handler_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A saved secret is sent only to the server it was saved for (review note 17.2). Before
// this, an admin could type another address beside a stored key and have BookMeet send the
// key there: with "Test connection", or by saving a new endpoint and waiting for the next
// call.

// keyCatcher is a stand-in model server that remembers every Authorization header it gets.
type keyCatcher struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

func newKeyCatcher(t *testing.T) *keyCatcher {
	t.Helper()
	c := &keyCatcher{}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.seen = append(c.seen, r.Header.Get("Authorization"))
		c.mu.Unlock()
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *keyCatcher) got(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.seen {
		if strings.Contains(h, key) {
			return true
		}
	}
	return false
}

func (c *keyCatcher) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.seen)
}

func TestLLMSettings_theSavedKeyGoesOnlyToItsOwnServer(t *testing.T) {
	const saved = "sk-saved-for-the-first-server"
	own, other := newKeyCatcher(t), newKeyCatcher(t)
	h, apiKey, _ := setupWorkspace(t)

	patch := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.RequireAuth(h.PatchLLMSettings)(rec, authReq(http.MethodPatch, "/v1/settings/llm", body, apiKey))
		return rec
	}
	test := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.RequireAuth(h.TestLLMSettings)(rec, authReq(http.MethodPost, "/v1/settings/llm/test", body, apiKey))
		return rec
	}
	if rec := patch(`{"enabled":true,"endpoint":"` + own.URL + `/v1","model":"m","api_key":"` + saved + `"}`); rec.Code != http.StatusOK {
		t.Fatalf("saving the endpoint and key: %d - %s", rec.Code, rec.Body)
	}

	// "Test connection" with the key box left blank, against another server: the call goes
	// out, without the saved key.
	if rec := test(`{"endpoint":"` + other.URL + `/v1","model":"m"}`); rec.Code != http.StatusOK {
		t.Fatalf("testing another server: %d - %s", rec.Code, rec.Body)
	}
	if other.calls() == 0 {
		t.Fatal("the test call never reached the other server, so this proves nothing")
	}
	if other.got(saved) {
		t.Fatal("the saved key was sent to a server it was not saved for")
	}

	// Saving another server as the endpoint without its key is refused, and nothing moves.
	rec := patch(`{"endpoint":"` + other.URL + `/v1"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not sent to any other server") {
		t.Fatalf("moving the endpoint and keeping the key: %d - %s; want 400", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), saved) {
		t.Fatalf("the refusal shows the key: %s", rec.Body)
	}
	if rec := test(`{"endpoint":"` + own.URL + `/v1","model":"m"}`); rec.Code != http.StatusOK || !own.got(saved) {
		t.Fatalf("after the refusal the key's own server no longer gets it (%d - %s)", rec.Code, rec.Body)
	}

	// Another path on the same server is the same server: the key stays and is used.
	if rec := patch(`{"endpoint":"` + own.URL + `/openai/v1"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"api_key_set":true`) {
		t.Fatalf("another path on the same server: %d - %s; want the key kept", rec.Code, rec.Body)
	}

	// Moving with the new server's own key works, and that key is what the new server gets.
	const second = "sk-entered-for-the-second-server"
	if rec := patch(`{"endpoint":"` + other.URL + `/v1","api_key":"` + second + `"}`); rec.Code != http.StatusOK {
		t.Fatalf("moving the endpoint with its key: %d - %s", rec.Code, rec.Body)
	}
	if rec := test(`{"endpoint":"` + other.URL + `/v1","model":"m"}`); rec.Code != http.StatusOK || !other.got(second) {
		t.Fatalf("the new server did not get its own key (%d - %s)", rec.Code, rec.Body)
	}
	if other.got(saved) {
		t.Fatal("the first server's key reached the second server")
	}

	// Moving to a server that takes no key (an explicit empty key) removes the saved one.
	before := own.calls()
	rec = patch(`{"endpoint":"` + own.URL + `/v1","api_key":""}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"api_key_set":false`) {
		t.Fatalf("moving to a server with no key: %d - %s; want the saved key removed", rec.Code, rec.Body)
	}
	if rec := test(`{"endpoint":"` + own.URL + `/v1","model":"m"}`); rec.Code != http.StatusOK || own.calls() == before {
		t.Fatalf("testing the keyless server: %d - %s", rec.Code, rec.Body)
	}
	if own.got(second) {
		t.Fatal("the second server's key was sent back to the first")
	}
}

func TestEmailSettings_theSavedPasswordStaysWithItsHost(t *testing.T) {
	h, db, key, _ := setupWorkspaceWithDB(t)
	patch := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.RequireAuth(h.PatchEmailSettings)(rec, authReq(http.MethodPatch, "/v1/settings/email", body, key))
		return rec
	}
	stored := func() (host, enc string) {
		t.Helper()
		if err := db.QueryRow(`SELECT smtp_host, smtp_pass_enc FROM server_settings WHERE id = 1`).Scan(&host, &enc); err != nil {
			t.Fatal(err)
		}
		return
	}
	if rec := patch(`{"smtp_host":"smtp.example.com","smtp_user":"me","smtp_pass":"original"}`); rec.Code != http.StatusOK {
		t.Fatalf("first save: %d - %s", rec.Code, rec.Body)
	}
	_, first := stored()

	// Another host, password box left blank: refused, nothing changes.
	rec := patch(`{"smtp_host":"smtp.taken.example","smtp_user":"me"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not sent to any other server") {
		t.Fatalf("changing the host and keeping the password: %d - %s; want 400", rec.Code, rec.Body)
	}
	if host, enc := stored(); host != "smtp.example.com" || enc != first {
		t.Fatalf("after the refusal the host is %q and the password changed=%v", host, enc != first)
	}

	// The same host, written differently, keeps its password.
	if rec := patch(`{"smtp_host":"SMTP.Example.com","smtp_user":"someone-else"}`); rec.Code != http.StatusOK {
		t.Fatalf("same host, other settings: %d - %s", rec.Code, rec.Body)
	}
	if _, enc := stored(); enc != first {
		t.Fatal("the password changed although none was sent")
	}

	// Clearing the host and then naming a new one does not get round it.
	if rec := patch(`{"smtp_host":""}`); rec.Code != http.StatusOK {
		t.Fatalf("clearing the host: %d - %s", rec.Code, rec.Body)
	}
	if rec := patch(`{"smtp_host":"smtp.taken.example"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a new host after clearing the old one, still no password: %d - %s; want 400", rec.Code, rec.Body)
	}

	// With the new host's own password, the move is saved.
	if rec := patch(`{"smtp_host":"smtp.taken.example","smtp_pass":"the-new-hosts-own"}`); rec.Code != http.StatusOK {
		t.Fatalf("changing the host with its password: %d - %s", rec.Code, rec.Body)
	}
	if host, enc := stored(); host != "smtp.taken.example" || enc == first || enc == "" {
		t.Fatalf("after the move the host is %q and the password is unchanged=%v", host, enc == first)
	}
}
