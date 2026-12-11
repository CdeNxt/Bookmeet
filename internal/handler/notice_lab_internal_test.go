//go:build noticelab

package handler

// Writes, as an HTML page, exactly what the owner's Telegram receives in each link-notice
// case (spec step 4), for proof screenshots. A tool for a person, left out of normal runs.
//
//	NOTICELAB_OUT=/tmp/notices.html go test -tags noticelab -run TestNoticeLab ./internal/handler/

import (
	"context"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoticeLab(t *testing.T) {
	out := os.Getenv("NOTICELAB_OUT")
	if out == "" {
		t.Skip("set NOTICELAB_OUT")
	}
	ctx := context.Background()
	type scene struct{ title, setup string }
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Link notices</title><style>
:root{color-scheme:light dark}body{font:15px/1.45 -apple-system,system-ui,sans-serif;margin:0;padding:16px;background:#e6ebee;color:#111}
@media(prefers-color-scheme:dark){body{background:#0e1621;color:#f2f2f2}.msg{background:#182533!important;color:#f2f2f2}.btn{background:#22303f!important;color:#6ab3f3!important}.case{color:#9aa7b3!important}}
.case{font-size:12px;text-transform:uppercase;letter-spacing:.04em;color:#556;margin:22px 0 6px}.msg{background:#fff;border-radius:12px;padding:10px 12px;max-width:440px;white-space:pre-wrap}
.btn{display:block;max-width:440px;margin-top:4px;padding:9px;border-radius:10px;background:#fff;color:#2a7ab9;text-align:center;font-weight:600}.none{font-style:italic;opacity:.75}
</style></head><body>`)
	run := func(s scene, do func(f *chatFixture)) {
		f := newChatFixture(t)
		before := f.ownerMessages()
		do(f)
		sent := f.tg.sent(ownerChat)[before:]
		fmt.Fprintf(&b, `<p class="case">%s</p>`, html.EscapeString(s.title+" · "+s.setup))
		if len(sent) == 0 {
			b.WriteString(`<div class="msg none">No message.</div>`)
		}
		for _, m := range sent {
			fmt.Fprintf(&b, `<div class="msg">%s</div>`, html.EscapeString(m))
		}
		if len(sent) > 0 {
			b.WriteString(`<div class="btn">New times for Bill</div>`)
		}
	}
	run(scene{"1. Meredith's case", "no times left, then it runs out, both switches on"}, func(f *chatFixture) {
		f.setNotice(t, noticeRanOut, true)
		f.fillCalendar()
		f.h.sweepEmptyLinks(ctx)
		f.runOut(t)
		f.h.sweepRanOut(ctx)
	})
	run(scene{"2. Ran out", "switch on"}, func(f *chatFixture) {
		f.setNotice(t, noticeRanOut, true)
		f.runOut(t)
		f.h.sweepRanOut(ctx)
	})
	run(scene{"3. Ran out", "default (off)"}, func(f *chatFixture) {
		f.runOut(t)
		f.h.sweepRanOut(ctx)
	})
	run(scene{"4. No times left", "switch off"}, func(f *chatFixture) {
		f.setNotice(t, noticeEmpty, false)
		f.fillCalendar()
		f.h.sweepEmptyLinks(ctx)
	})
	run(scene{"5. Hosted account", "only an exception would open the day"}, func(f *chatFixture) {
		f.h.hostedAccount = true
		_, _ = f.h.db.Exec(`UPDATE server_settings SET assistant_exceptions = 0 WHERE id = 1`)
		_, _ = f.h.db.Exec(`DELETE FROM availability_rules WHERE day_of_week = ?`, int(f.day.Weekday()))
		f.h.sweepEmptyLinks(ctx)
	})
	b.WriteString(`</body></html>`)
	_ = os.MkdirAll(filepath.Dir(out), 0o755)
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
