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
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/branding"
	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/i18n"
	"github.com/calnode/calnode/internal/mailer"
	"github.com/calnode/calnode/internal/plan"
)

// proofLogo uploads a plain stand-in logo for account 2, the way the branding page does.
func proofLogo(t *testing.T, w *world, tn *tenant) {
	img := image.NewRGBA(image.Rect(0, 0, 360, 90))
	for x := 0; x < 360; x++ {
		for y := 0; y < 90; y++ {
			img.Set(x, y, color.RGBA{0xc2, 0x41, 0x0c, 0xff})
		}
	}
	var pic bytes.Buffer
	_ = png.Encode(&pic, img)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile("logo", "logo.png")
	_, _ = part.Write(pic.Bytes())
	_ = mw.Close()
	r := httptest.NewRequest("POST", "http://example.test/v1/settings/branding/logo", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Cookie", asSession(tn.session)["Cookie"])
	r.RemoteAddr = "10.200.0.1:4000"
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, r)
	if rec.Code >= 300 {
		t.Logf("proof lab: logo upload %d %s (shots will have no logo)", rec.Code, rec.Body)
	}
}

func TestProofLab(t *testing.T) {
	port, _ := strconv.Atoi(os.Getenv("PROOFLAB_PORT"))
	if port == 0 {
		t.Skip("set PROOFLAB_PORT to run the proof lab")
	}
	// Billing on, against a stand-in Stripe whose Checkout page the lab serves (step 3).
	t.Setenv("BOOKMEET_BILLING_STRIPE_SECRET_KEY", "sk_test_stand_in")
	t.Setenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_MONTHLY", testPriceMonthly)
	t.Setenv("BOOKMEET_BILLING_STRIPE_PRICE_PRO_YEARLY", testPriceYearly)
	t.Setenv("BOOKMEET_BILLING_STRIPE_WEBHOOK_SECRET", testWebhookKey)
	// BookMeet's own Zoom app, so Connected apps can show Zoom (5b). Its Google app only with
	// PROOFLAB_GOOGLE=1 (for the Gmail card): with it, the fixture's stand-in calendar is
	// checked against the real Google and booking fails, so shots of a booking go without.
	w := newWorldWith(t, func(c *config.Config) {
		if os.Getenv("PROOFLAB_GOOGLE") == "1" {
			c.GoogleClientID, c.GoogleClientSecret = "lab-google-client", "lab-google-secret"
		}
		c.ZoomClientID, c.ZoomClientSecret = "lab-zoom-client", "lab-zoom-secret"
	})
	w.openConsole()
	one, two := w.tenants[1], w.tenants[2]
	w.setPlan(two.id, "")
	// Who the app is signed in as (step 5b walks the settings as each): account 2's owner (a
	// hosted customer), the operator's owner, or a member of the operator's organisation.
	member := &tenant{id: one.id, userID: "lab-member"}
	w.exec(one.id, `INSERT INTO users (id, email, name, iana_timezone) VALUES (?, 'member@alpha.example', 'Alpha Member', 'UTC')`, member.userID)
	member.session, _ = w.signIn(member)
	as := two
	w.org(two.id).handler.SetHosted(true) // a customer on the shared service, as in production
	stripeFake, stripeSrv := newFakeStripe(t)
	w.m.bill.SetAPIBase(stripeSrv.URL)
	stripeFake.checkoutBase = fmt.Sprintf("http://127.0.0.1:%d/prooflab/checkout/", port)
	var lastSub string
	for i := 2; i <= 10; i++ {
		if res := w.newLink(two, i); res.isError {
			t.Fatalf("link %d: %s", i, res.text)
		}
	}
	made := 10
	proofLogo(t, w, two)

	app := http.NewServeMux()
	app.HandleFunc("/prooflab/plan", func(rw http.ResponseWriter, r *http.Request) {
		to := r.URL.Query().Get("to")
		if to != "free" && to != "pro" && to != "none" {
			http.Error(rw, "to=free, pro or none (follow payment)", http.StatusBadRequest)
			return
		}
		if to == "none" {
			to = ""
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
	app.HandleFunc("/prooflab/as", func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("who") {
		case "hosted":
			as = two
		case "operator":
			as = one
		case "member":
			as = member
		default:
			http.Error(rw, "who=hosted, operator or member", http.StatusBadRequest)
			return
		}
		fmt.Fprintf(rw, "signed in as %s\n", r.URL.Query().Get("who"))
	})
	// Zoom and Send from my Gmail switched on (or off) for account 2, as the operator would.
	app.HandleFunc("/prooflab/apps", func(rw http.ResponseWriter, r *http.Request) {
		on := r.URL.Query().Get("on") == "1"
		for _, flag := range []string{"zoom", "send_from_gmail"} {
			rec := w.console("PUT", "/v1/console/flags", map[string]any{"organisation": two.id, "flag": flag, "on": on})
			fmt.Fprintf(rw, "%s: %d, on %v\n", flag, rec.Code, on)
		}
	})
	// Chat on account 2's booking page (step 6's AI button label shows only then).
	app.HandleFunc("/prooflab/chat", func(rw http.ResponseWriter, r *http.Request) {
		on := r.URL.Query().Get("on") == "1"
		rec := w.console("PUT", "/v1/console/flags", map[string]any{"organisation": two.id, "flag": "book_by_chat", "on": on})
		fmt.Fprintf(rw, "book_by_chat: %d, on %v\n", rec.Code, on)
	})
	// BookMeet's switch for account 2's assistant (a hosted account has none of its own).
	app.HandleFunc("/prooflab/assistant", func(rw http.ResponseWriter, r *http.Request) {
		on := r.URL.Query().Get("on") == "1"
		rec := w.console("PUT", "/v1/console/flags", map[string]any{"organisation": two.id, "flag": "agent_assistant", "on": on})
		fmt.Fprintf(rw, "assistant flag: %d, on %v\n", rec.Code, on)
	})
	// The stand-in for Stripe's Checkout page: pay with a test card, then back to BookMeet.
	app.HandleFunc("/prooflab/checkout/{id}", func(rw http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if r.Method == "POST" {
			lastSub = stripeFake.pay(id, "active")
			back, _ := url.Parse(strings.Replace(stripeFake.success[id], "{CHECKOUT_SESSION_ID}", id, 1))
			http.Redirect(rw, r, back.RequestURI(), http.StatusSeeOther) // to the lab's own address
			return
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		price := "$12.00 per month"
		if stripeFake.sessions[id]["price"] == testPriceYearly {
			price = "$120.00 per year"
		}
		fmt.Fprintf(rw, `<!doctype html><meta name="viewport" content="width=device-width"><body style="font-family:system-ui;margin:0;padding:24px;background:#f6f9fc"><p style="font-size:12px;color:#888;text-transform:uppercase">Stand-in for Stripe Checkout (test mode)</p><h1 style="font-size:20px">Subscribe to BookMeet Pro</h1><p style="font-size:28px;font-weight:600">%s</p><p>Card 4242 4242 4242 4242</p><form method="post"><button style="font-size:16px;padding:12px 20px;background:#635bff;color:#fff;border:0;border-radius:6px">Subscribe</button></form></body>`, html.EscapeString(price))
	})
	// Stripe moves the subscription and tells BookMeet with a signed webhook.
	app.HandleFunc("/prooflab/stripe/state", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sub := stripeFake.set(lastSub, q.Get("status"), q.Get("cancel") == "1")
		typ := "customer.subscription.updated"
		if q.Get("status") == "canceled" {
			typ = "customer.subscription.deleted"
		}
		code := w.webhook(fmt.Sprintf("evt_lab_%d", time.Now().UnixNano()), typ, sub)
		fmt.Fprintf(rw, "webhook %s %s: %d; plan %s\n", typ, q.Get("status"), code, w.planName(two.id))
	})
	// Telegram for account 2 in one of the three states the pages show (spec step 4).
	app.HandleFunc("/prooflab/telegram", func(rw http.ResponseWriter, r *http.Request) {
		state := r.URL.Query().Get("state")
		db := w.org(two.id).db
		token, on := "", false
		switch state {
		case "connect", "on":
			token, on = "stand-in", true
		}
		_, _ = db.Exec(`UPDATE server_settings SET telegram_bot_token_enc = ?, telegram_bot_username = 'BookMeetBot' WHERE id = 1`, token)
		w.console("PUT", "/v1/console/flags", map[string]any{"organisation": two.id, "flag": "telegram", "on": on})
		_, _ = db.Exec(`DELETE FROM telegram_links WHERE user_id = ?`, two.userID)
		if state == "on" {
			_, _ = db.Exec(`INSERT INTO telegram_links (user_id, chat_id, telegram_name, linked_at) VALUES (?, 4242, 'Bravo', ?)`, two.userID, time.Now().UTC().Format(time.RFC3339))
		}
		fmt.Fprintf(rw, "telegram: %s\n", state)
	})
	// A guest email as rendered (confirmation), in the language asked for.
	app.HandleFunc("/prooflab/email", func(rw http.ResponseWriter, r *http.Request) {
		start := time.Now().UTC().AddDate(0, 0, 5).Truncate(time.Hour)
		d := mailer.BookingData{BookingID: "proof-1", EventTypeName: "Intro call", EventTypeSlug: two.slug,
			HostName: "Bravo Owner", OrganizerName: "Alex Guest", OrganizerEmail: "alex@example.com",
			OrganizerTimezone: "America/Los_Angeles", StartAt: start, EndAt: start.Add(30 * time.Minute),
			ManageURL: "https://example.test/manage/proof", BaseURL: "https://example.test", BrandName: "Bravo",
			Locale: i18n.Get(r.URL.Query().Get("lang"))}
		// The account's branding as its guests' emails get it: BookMeet's looks on Free (2b).
		brand := branding.Load(r.Context(), w.org(two.id).db)
		if w.planName(two.id) != plan.Pro {
			brand = brand.FreeLooks()
		}
		brand.ApplyTo(&d, "http://127.0.0.1:"+strconv.Itoa(port))
		d.BaseURL = "http://127.0.0.1:" + strconv.Itoa(port)
		_, text, page, _ := mailer.RenderBody("confirmation", d)
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Query().Get("part") == "text" {
			fmt.Fprintf(rw, `<!doctype html><meta name="viewport" content="width=device-width"><pre style="font:14px/1.5 ui-monospace,monospace;white-space:pre-wrap;padding:16px">%s</pre>`, html.EscapeString(text))
			return
		}
		_, _ = rw.Write([]byte(page))
	})
	// The embed widget on a stand-in outside page.
	app.HandleFunc("/prooflab/embed", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(rw, `<!doctype html><meta name="viewport" content="width=device-width"><body style="margin:0;padding:16px;font-family:system-ui"><p>An outside website with the BookMeet widget:</p><script src="/embed.js"></script><calnode-booking slug="%s"></calnode-booking></body>`, html.EscapeString(two.slug))
	})
	app.HandleFunc("/prooflab/paths", func(rw http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(rw).Encode(map[string]string{"link": "/i/" + two.linkToken, "manage": "/manage/" + two.manageToken,
			"person": "/u/" + two.handle, "book": "/book/" + two.slug})
	})
	// Everything else is the customer app, as account 2's owner.
	app.Handle("/", http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		r.Host = "example.test"
		if r.Header.Get("Origin") != "" { // the browser's origin is the lab's own address
			r.Header.Set("Origin", "http://example.test")
		}
		// Signed in for the app; guest pages are seen as a guest sees them.
		if strings.HasPrefix(r.URL.Path, "/admin") || strings.HasPrefix(r.URL.Path, "/v1/") && !strings.HasPrefix(r.URL.Path, "/v1/public") {
			r.Header.Set("Cookie", asSession(as.session)["Cookie"])
		}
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
