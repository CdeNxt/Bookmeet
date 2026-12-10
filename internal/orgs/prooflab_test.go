//go:build prooflab

package orgs

// A local stand-in of BookMeet for proof screenshots of plans and limits. It is a tool for
// a person (or a screenshot script), not a check: it is left out of every normal run.
//
//	PROOFLAB_PORT=3091 go test -tags prooflab -run TestProofLab -timeout 0 ./internal/orgs/
//
// It serves, on that port and the next:
//
//	:PORT    the customer app, signed in as account 2's owner (a Free account with 10 active
//	         links and 1 calendar). /admin/... is the app.
//	:PORT+1  the console, as the operator.
//
// and on :PORT, for the script:
//
//	GET /prooflab/plan?to=free|pro    switches account 2's plan through the console (recorded)
//	GET /prooflab/link                asks for one more link the way an AI app does, and
//	                                  shows exactly what the AI app is told

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProofLab(t *testing.T) {
	port, _ := strconv.Atoi(os.Getenv("PROOFLAB_PORT"))
	if port == 0 {
		t.Skip("set PROOFLAB_PORT to run the proof lab")
	}
	w, _, two := consoleWorld(t)
	w.setPlan(two.id, "")
	for i := 2; i <= 10; i++ {
		if res := w.newLink(two, i); res.isError {
			t.Fatalf("link %d: %s", i, res.text)
		}
	}
	made := 10

	app := http.NewServeMux()
	app.HandleFunc("/prooflab/plan", func(rw http.ResponseWriter, r *http.Request) {
		to := r.URL.Query().Get("to")
		if to != "free" && to != "pro" {
			http.Error(rw, "to=free or to=pro", http.StatusBadRequest)
			return
		}
		// Through the console, so it is recorded as a change made there would be.
		rec := w.console("PUT", "/v1/console/customers/2/plan", map[string]any{"override": to, "note": "proof lab"})
		fmt.Fprintf(rw, "account 2: %d; now %s; %d active links\n", rec.Code, to, w.activeLinks(two.id))
	})
	app.HandleFunc("/prooflab/link", func(rw http.ResponseWriter, r *http.Request) {
		made++
		_, out, _ := w.rpc(two.apiKey, "tools/call", map[string]any{"name": "create_personal_link", "arguments": map[string]any{
			"guest_name": fmt.Sprintf("Guest %d", made), "event_type": two.slug,
			"windows": []map[string]any{{"date": dayAhead(5), "start": "10:00", "end": "12:00"}},
		}})
		result, _ := out["result"].(map[string]any)
		var said []string
		if content, ok := result["content"].([]any); ok {
			for _, c := range content {
				if m, ok := c.(map[string]any); ok {
					if s, ok := m["text"].(string); ok {
						said = append(said, s)
					}
				}
			}
		}
		raw, _ := json.MarshalIndent(result, "", "  ")
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(rw, toolPage, html.EscapeString(fmt.Sprintf("create_personal_link for \"Guest %d\"", made)),
			html.EscapeString(strings.Join(said, "\n\n")), html.EscapeString(string(raw)), w.activeLinks(two.id))
	})
	// Everything else is the customer app, as account 2's owner.
	app.Handle("/", http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		r.Host = "example.test"
		r.Header.Set("Cookie", asSession(two.session)["Cookie"])
		w.h.ServeHTTP(rw, r)
	}))
	door := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		r.Host = doorHost
		r.RemoteAddr = "127.0.0.1:51000"
		for k, v := range asLogin(operatorLogin, ownPage) {
			r.Header.Set(k, v)
		}
		w.door.ServeHTTP(rw, r)
	})

	go func() {
		t.Logf("console on http://127.0.0.1:%d", port+1)
		_ = http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", port+1), door)
	}()
	t.Logf("customer app (account 2, Free) on http://127.0.0.1:%d/admin/", port)
	if err := http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", port), app); err != nil {
		t.Fatal(err)
	}
}

func dayAhead(n int) string {
	return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02")
}

const toolPage = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>What the AI app is told</title>
<style>
:root { color-scheme: light dark; }
body { font: 15px/1.5 system-ui, sans-serif; margin: 0; padding: 20px; background: #f6f5f8; color: #1c1b22; }
@media (prefers-color-scheme: dark) { body { background: #111015; color: #eeedf2; } .box { background: #1c1a22 !important; border-color: #333 !important; } pre { background: #0b0a0e !important; } }
h1 { font-size: 13px; text-transform: uppercase; letter-spacing: .05em; color: #888; margin: 0 0 6px; }
.box { background: #fff; border: 1px solid #ddd; border-radius: 10px; padding: 14px 16px; margin-bottom: 18px; max-width: 760px; }
.said { font-size: 17px; white-space: pre-wrap; }
pre { font: 12px/1.45 ui-monospace, monospace; background: #f0eff3; padding: 12px; border-radius: 8px; white-space: pre-wrap; word-break: break-word; margin: 0; }
</style></head><body>
<h1>The AI app called</h1><div class="box">%s</div>
<h1>The words it gets back</h1><div class="box said">%s</div>
<h1>Everything in the reply</h1><div class="box"><pre>%s</pre></div>
<h1>Active links in the account now</h1><div class="box">%d</div>
</body></html>`
