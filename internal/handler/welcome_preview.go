// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/branding"
)

// The welcome preview (spec step 6): the real booking, manage or directory page, drawn by
// the same templates as the public pages, with the welcome text the owner is typing and
// not yet saved. Settings shows it in a sandboxed, phone-sized frame. Nothing is written.
//
// It is the account's own page as its guests would see it, so the plan rules apply as
// they do on the public page (loadBranding): a Free account never sees its stored Pro
// looks here either. Welcome text is on both plans.

// WelcomePreviewPath is the signed-in preview route.
const WelcomePreviewPath = "/v1/settings/branding/preview"

type previewCopyKey struct{}

// withPreviewCopy carries unsaved welcome text to loadBranding for this one request.
func withPreviewCopy(ctx context.Context, c map[string]string) context.Context {
	return context.WithValue(ctx, previewCopyKey{}, c)
}

// isPreview reports whether this request draws the welcome preview.
func isPreview(ctx context.Context) bool {
	_, ok := ctx.Value(previewCopyKey{}).(map[string]string)
	return ok
}

// applyPreviewCopy overlays the unsaved welcome text, if this request is a preview.
func applyPreviewCopy(ctx context.Context, b *branding.Settings) {
	c, ok := ctx.Value(previewCopyKey{}).(map[string]string)
	if !ok {
		return
	}
	merged := map[string]string{}
	for k, v := range b.PublicCopy {
		merged[k] = v
	}
	for k, v := range c {
		merged[k] = v
	}
	b.PublicCopy = merged
}

// parsePreviewCopy reads the unsaved text with the same rules as saving it (PatchBranding).
func parsePreviewCopy(raw string) (map[string]string, error) {
	out := map[string]string{}
	if raw == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, errors.New("copy must be a JSON object")
	}
	defaults := branding.DefaultPublicCopy()
	for k, v := range out {
		if _, ok := defaults[k]; !ok {
			return nil, errors.New("unknown public copy field")
		}
		if len(v) > 500 {
			return nil, errors.New("public copy fields must be 500 bytes or fewer")
		}
		out[k] = strings.TrimSpace(v)
	}
	return out, nil
}

// previewWriter holds the page so its headers and markup can be adjusted for the frame.
type previewWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (p *previewWriter) Header() http.Header         { return p.header }
func (p *previewWriter) Write(b []byte) (int, error) { return p.body.Write(b) }
func (p *previewWriter) WriteHeader(s int)           { p.status = s }

// WelcomePreview handles GET /v1/settings/branding/preview?page=booking|manage|directory
// &copy=<JSON of unsaved welcome text> (admin, like the settings it previews).
func (h *Handler) WelcomePreview(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	page := r.URL.Query().Get("page")
	if page != "booking" && page != "manage" && page != "directory" {
		h.writeError(w, http.StatusBadRequest, "page must be booking, manage or directory")
		return
	}
	c, err := parsePreviewCopy(r.URL.Query().Get("copy"))
	if err != nil {
		h.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	r = r.WithContext(withPreviewCopy(r.Context(), c))

	pw := &previewWriter{header: http.Header{}, status: http.StatusOK}
	switch page {
	case "booking":
		slug, err := h.previewEventType(r.Context(), user.ID)
		if err != nil {
			h.previewMissing(w, "Make an event type first; its booking page is what this shows.")
			return
		}
		h.renderBookPage(pw, r, slug, nil)
	case "directory":
		var handle sql.NullString
		_ = h.db.QueryRowContext(r.Context(), `SELECT handle FROM users WHERE id = ?`, user.ID).Scan(&handle)
		if !handle.Valid || handle.String == "" {
			h.previewMissing(w, "Set your page address in Settings → Profile; your directory page lives there.")
			return
		}
		r.SetPathValue("handle", handle.String)
		h.PersonPage(pw, r)
	case "manage":
		if !h.renderManageSample(pw, r, user.ID) {
			h.previewMissing(w, "Make an event type first; a booking of it is what this shows.")
			return
		}
	}

	html := pw.body.String()
	// The page says which page it is (the skin tells pages apart by address, and this one
	// is the preview's) and that it is not for search engines.
	html = strings.Replace(html, "</head>", `<meta name="bookmeet-page" content="`+page+`"><meta name="robots" content="noindex">`+"\n</head>", 1)
	// Before any of the page's own scripts: the preview only shows, it never books, moves or
	// cancels anything.
	if i := strings.Index(html, "<head>"); i >= 0 {
		html = html[:i+len("<head>")] + previewGuard + html[i+len("<head>"):]
	}
	html = strings.Replace(html, "</body>", previewScript+"\n</body>", 1)

	for k, v := range pw.header {
		w.Header()[k] = v
	}
	// Only BookMeet's own settings page may frame it; the public pages refuse all framing.
	w.Header().Set("Content-Security-Policy", strings.Replace(w.Header().Get("Content-Security-Policy"),
		"frame-ancestors 'none'", "frame-ancestors 'self'", 1))
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Del("Content-Length")
	w.WriteHeader(pw.status)
	_, _ = w.Write([]byte(html))
}

// previewEventType is the signed-in person's first active event type.
func (h *Handler) previewEventType(ctx context.Context, userID string) (string, error) {
	var slug string
	err := h.db.QueryRowContext(ctx, `
		SELECT slug FROM event_types
		WHERE user_id = ? AND is_active = 1 AND archived_at IS NULL
		ORDER BY display_order, created_at LIMIT 1`, userID).Scan(&slug)
	return slug, err
}

// renderManageSample draws the manage page for an example booking of the person's first
// event type, tomorrow at ten. No booking is made; its buttons go nowhere.
func (h *Handler) renderManageSample(w http.ResponseWriter, r *http.Request, userID string) bool {
	slug, err := h.previewEventType(r.Context(), userID)
	if err != nil {
		return false
	}
	var etName, locType, locValue, hostName, accent string
	var durMins, maxDays, weekStart int
	if err := h.db.QueryRowContext(r.Context(), `
		SELECT et.name, et.duration_minutes, et.max_future_days, et.location_type, COALESCE(et.location_value,''),
		       u.name, u.booking_accent, u.week_start
		FROM event_types et JOIN users u ON u.id = et.user_id WHERE et.slug = ?`, slug).
		Scan(&etName, &durMins, &maxDays, &locType, &locValue, &hostName, &accent, &weekStart); err != nil {
		return false
	}
	loc := h.resolveLocale(r)
	start := time.Now().UTC().AddDate(0, 0, 1).Truncate(24 * time.Hour).Add(10 * time.Hour)
	accent = accentOrDefault(accent)
	h.renderManage(w, r, managePageData{
		AccentColor: accent, AccentForeground: accentForeground(accent), WeekStart: weekStart,
		Token: "preview", BookingID: "preview", EventTypeName: etName, EventTypeSlug: slug,
		HostName: hostName, HostInitial: firstRune(hostName), SoleHostName: hostName,
		DurationLabel: durationLabel(durMins, loc), LocationLabel: locationLabel(locType, locValue, loc),
		MaxFutureDays: maxDays, DurationMinutes: durMins, CurrentStartISO: start.Format(time.RFC3339),
		OrganizerTZ: "UTC", Status: "confirmed",
		SlotsURL: "/v1/event-types/" + url.PathEscape(slug) + "/slots", ActionBase: WelcomePreviewPath,
	}, loc)
	return true
}

// previewMissing says, inside the frame, why there is nothing to show yet.
func (h *Handler) previewMissing(w http.ResponseWriter, why string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><body style="font:15px/1.5 system-ui;padding:24px;color:#374151"><p>` +
		strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(why) + `</p></body>`))
}

// previewGuard runs first in the frame: any request that is not a plain read is refused, so
// nothing done inside a preview reaches the account (no booking, no move, no cancel). The
// frame's sandbox already blocks form submission and top navigation.
const previewGuard = `<script>(function(){
 var no=function(){return Promise.reject(new Error('preview: nothing is sent'))};
 var f=window.fetch;window.fetch=function(u,o){var m=((o&&o.method)||(u&&u.method)||'GET').toUpperCase();return m==='GET'||m==='HEAD'?f.apply(this,arguments):no()};
 var open=XMLHttpRequest.prototype.open;XMLHttpRequest.prototype.open=function(m){if(String(m).toUpperCase()!=='GET')throw new Error('preview: nothing is sent');return open.apply(this,arguments)};
 if(navigator.sendBeacon)navigator.sendBeacon=function(){return false};
})();</script>`

// previewScript runs inside the sandboxed frame. It tells Settings which welcome spots are
// on the page, outlines the one whose field has focus, and reports a tap on a spot so
// Settings can jump to its field. It talks only to the page that framed it.
const previewScript = `<style>[data-copy-key]{cursor:pointer;transition:outline-color .15s}
[data-copy-key].bm-preview-on{outline:3px solid #f59e0b;outline-offset:4px;border-radius:6px}</style>
<script>(function(){
 if(window.parent===window)return;
 function spots(){return Array.prototype.map.call(document.querySelectorAll('[data-copy-key]'),function(e){return e.dataset.copyKey})}
 function tell(){window.parent.postMessage({type:'bm-preview-ready',spots:spots(),ai:!!document.getElementById('asst-open-inline')},'*')}
 addEventListener('load',function(){setTimeout(tell,50)});
 addEventListener('message',function(e){
  if(e.source!==window.parent||!e.data||e.data.type!=='bm-highlight')return;
  document.querySelectorAll('.bm-preview-on').forEach(function(x){x.classList.remove('bm-preview-on')});
  var el=e.data.key&&document.querySelector('[data-copy-key="'+String(e.data.key).replace(/[^a-z_]/g,'')+'"]');
  var tip=document.getElementById('bm-preview-tip');if(tip)tip.remove();
  if(!el)return;
  el.classList.add('bm-preview-on');
  // A spot this screen size doesn't show (the header note on a phone): say so, at the top.
  if(!el.getClientRects().length){tip=document.createElement('div');tip.id='bm-preview-tip';tip.textContent='Not shown on phones. Tablets and computers show it in the header.';tip.setAttribute('style','position:fixed;left:8px;right:8px;top:8px;z-index:9999;padding:8px 10px;border-radius:8px;background:#fef3c7;color:#78350f;font:500 13px/1.4 system-ui');document.body.appendChild(tip);window.scrollTo({top:0,behavior:'smooth'});return}
  // Scroll the frame's own page only: scrollIntoView would move the settings page too.
  var r=el.getBoundingClientRect();window.scrollTo({top:Math.max(0,window.scrollY+r.top-(innerHeight-r.height)/2),behavior:'smooth'})
 });
 document.addEventListener('click',function(e){
  var el=e.target.closest&&e.target.closest('[data-copy-key]');
  if(!el)return;e.preventDefault();e.stopPropagation();
  window.parent.postMessage({type:'bm-preview-pick',key:el.dataset.copyKey},'*');
 },true);
})();</script>`
