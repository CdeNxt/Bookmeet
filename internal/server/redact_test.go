package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedactTokenPaths(t *testing.T) {
	secret := strings.Repeat("token", 9) // made up: nothing real
	for _, path := range []string{
		"/manage/" + secret,
		"/manage/" + secret + "/cancel",
		"/room/" + secret,
		"/approve/" + secret,
		"/i/" + secret,
		"/i/" + secret + "/k/" + secret + "/slots",
		"/join/" + secret,
		"/v1/invites/" + secret,
		"/v1/invites/" + secret + "/claim",
		"/admin/invite/" + secret,
	} {
		if got := redactTokenPaths(path); strings.Contains(got, secret) || !strings.HasSuffix(got, "/[redacted]") {
			t.Errorf("redactTokenPaths(%q) = %q", path, got)
		}
	}
	for _, path := range []string{"/", "/admin/console", "/v1/console/invitations", "/book/intro-call", "/joined"} {
		if got := redactTokenPaths(path); got != path {
			t.Errorf("redactTokenPaths(%q) = %q, want it unchanged", path, got)
		}
	}
}

// An invitation link is a credential: the request log, and a recovered panic, must not
// carry it (review note 16).
func TestLogging_neverWritesAnInvitationLink(t *testing.T) {
	token := strings.Repeat("invitation", 4) + "abc" // made up, the length of a real one
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	h := RequestID(Logging(logger, Recover(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			panic("boom")
		}
		w.WriteHeader(http.StatusOK)
	}))))
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, "/join/"+token, nil))
	}
	logged := out.String()
	if strings.Contains(logged, token) {
		t.Fatalf("the log carries the invitation link:\n%s", logged)
	}
	if strings.Count(logged, `"path":"/join/[redacted]"`) < 3 {
		t.Fatalf("want the redacted path in both request lines and the panic line:\n%s", logged)
	}
}
