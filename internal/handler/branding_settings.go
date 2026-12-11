// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package handler

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/branding"
	"github.com/calnode/calnode/internal/i18n"
	"github.com/calnode/calnode/internal/mailer"
	"github.com/calnode/calnode/internal/plan"
	"github.com/disintegration/imaging"
)

// logoPath is the served path for the instance logo. The stored value carries a
// cache-busting ?v=<unix> so re-uploads aren't masked by email/browser caching.
const logoServePath = "/branding/logo"

// bannerServePath is the served path for the instance banner image.
const bannerServePath = "/branding/banner"

//go:embed assets/bookmeet-email-header.png
var bookmeetEmailHeader []byte

func (h *Handler) ServeBookmeetEmailHeader(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, "bookmeet-email-header.png", time.Time{}, bytes.NewReader(bookmeetEmailHeader))
}

// The BookMeet mark beside a Free account's "Powered by BookMeet" in guest emails (spec
// step 2b). Email clients don't show SVG, so this one is a PNG.
//
//go:embed assets/bookmeet-mark.png
var bookmeetMark []byte

func (h *Handler) ServeBookmeetMark(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, "bookmeet-mark.png", time.Time{}, bytes.NewReader(bookmeetMark))
}

// The image a link preview shows (Messages, Slack, social cards): the white wordmark on the
// dark dot field, 1200x630.
//
//go:embed assets/bookmeet-share.png
var bookmeetShareImage []byte

const shareImagePath = "/branding/bookmeet-share.png"

func (h *Handler) ServeBookmeetShareImage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, "bookmeet-share.png", time.Time{}, bytes.NewReader(bookmeetShareImage))
}

// publicHeadHTML is what every public page puts in its <head>: the link-preview tags, then
// the skin. Preview readers need an absolute image address, hence the public base URL.
func (h *Handler) publicHeadHTML(glassTint int) template.HTML {
	img := template.HTMLEscapeString(strings.TrimRight(h.publicURL(), "/") + shareImagePath)
	return template.HTML(`<meta property="og:type" content="website">
<meta property="og:site_name" content="Bookmeet">
<meta property="og:image" content="` + img + `">
<meta property="og:image:type" content="image/png">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta property="og:image:alt" content="Bookmeet">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:image" content="` + img + `">
<meta name="bookmeet-glass" content="` + strconv.Itoa(glassTint) + `">
` + bookmeetSkinHTML) // #nosec G203 -- fixed markup; the one variable part (the share image URL) is HTML-escaped above and the tint is an integer
}

// brandingSettings is the instance-wide brand identity. The definition lives in
// internal/branding so the background worker can load it too (reminder emails);
// this alias keeps the handler's existing references unchanged.
type brandingSettings = branding.Settings

// loadBranding reads the brand identity guests see. The account's own logo shows only on
// Pro (spec step 2); on Free it is kept, unseen, and returns on upgrade. The settings page
// reads the stored row itself (branding.Load), so the owner still sees and keeps theirs.
//
// Step 2b widens that to every Pro look (branding.FreeLooks): banner, email header, theme,
// glass and effects too, and a Free account's guests get the bigger "Powered by BookMeet".
func (h *Handler) loadBranding(ctx context.Context) brandingSettings {
	b := branding.Load(ctx, h.db)
	if !h.ProLooks(ctx) {
		b = b.FreeLooks()
	}
	applyPreviewCopy(ctx, &b) // the welcome preview's unsaved text (step 6); a no-op elsewhere
	return b
}

// ProLooks reports whether the account's own looks show to guests and may be changed: Pro
// only. The operator's own organisation is always Pro (plans.go).
func (h *Handler) ProLooks(ctx context.Context) bool { return h.planNow(ctx).Plan == plan.Pro }

// LogoAllowed is ProLooks under its step 2 name; the worker is handed it for reminders.
func (h *Handler) LogoAllowed(ctx context.Context) bool { return h.ProLooks(ctx) }

// pageLogoHeight scales the email logo height up ~1.3× for the roomier public
// booking/manage/directory page headers.
func pageLogoHeight(emailPx int) int {
	if emailPx <= 0 {
		emailPx = 28
	}
	return (emailPx*13 + 5) / 10
}

// validatedLegalURL trims and validates an operator-supplied legal link. Empty is
// allowed (the link is hidden). Non-empty must be an absolute http(s) URL with a host.
func validatedLegalURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if len(raw) > 500 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return raw, true
}

// opacityCSS turns a 20–100 percentage into a CSS opacity value ("1", "0.6", …).
func opacityCSS(pct int) string {
	if pct <= 0 || pct > 100 {
		pct = 100
	}
	return strconv.FormatFloat(float64(pct)/100, 'f', -1, 64)
}

// applyBranding stamps the instance brand identity onto booking email data so
// every outbound email carries the configured wordmark/logo. The logo is stored
// as a relative path; emails need an absolute URL, so it's prefixed with the
// public base URL here. Cheap single-row read; called once per send batch.
func (h *Handler) applyBranding(ctx context.Context, d *mailer.BookingData) {
	h.loadBranding(ctx).ApplyTo(d, h.publicURL())
}

// GetBranding handles GET /v1/settings/branding (admin).
func (h *Handler) GetBranding(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	b := branding.Load(r.Context(), h.db) // the stored logo, whatever the plan
	h.writeJSON(w, http.StatusOK, map[string]any{
		"email_header":        b.EmailHeader,
		"group_times":         b.GroupTimes,
		"public_theme":        b.PublicTheme,
		"glass_tint":          b.GlassTint,
		"public_copy":         b.PublicCopy,
		"default_public_copy": branding.DefaultPublicCopy(),
		"booking_effect":      b.BookingEffect,
		"cancel_effect":       b.CancelEffect,
		"business_name":       b.BusinessName,
		"logo_shown":          h.LogoAllowed(r.Context()), // false on Free: kept, not shown to guests
		// pro_looks: the account may change its own logo, banner and look (spec step 2b).
		// On Free the page marks them Pro with Upgrade; the values below are what is stored.
		"pro_looks":         h.ProLooks(r.Context()),
		"logo_url":          b.LogoURL,
		"logo_height":       b.LogoHeight,
		"logo_opacity":      b.LogoOpacity,
		"banner_url":        b.BannerURL,
		"banner_opacity":    b.BannerOpacity,
		"privacy_url":       b.PrivacyURL,
		"terms_url":         b.TermsURL,
		"fallback_locale":   b.FallbackLocale,
		"supported_locales": i18n.SupportedLocales(),
	})
}

// PatchBranding handles PATCH /v1/settings/branding (admin). Business name only;
// the logo is managed via the upload/delete endpoints.
func (h *Handler) PatchBranding(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req struct {
		EmailHeader   *string            `json:"email_header"`
		GroupTimes    *bool              `json:"group_times"`
		PublicTheme   *string            `json:"public_theme"`
		GlassTint     *int               `json:"glass_tint"`
		PublicCopy    *map[string]string `json:"public_copy"`
		BookingEffect *string            `json:"booking_effect"`
		CancelEffect  *string            `json:"cancel_effect"`
		// Still accepted from older clients and stored, but nothing reads it: "Powered by
		// BookMeet" shows on every guest page (spec step 2).
		HideAttribution *bool  `json:"hide_attribution"`
		BusinessName    string `json:"business_name"`
		LogoHeight      int    `json:"logo_height"`
		LogoOpacity     int    `json:"logo_opacity"`
		BannerOpacity   int    `json:"banner_opacity"`
		PrivacyURL      string `json:"privacy_url"`
		TermsURL        string `json:"terms_url"`
		FallbackLocale  string `json:"fallback_locale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	// A Free account keeps what it has stored but may not change a Pro look (spec step 2b).
	// Sizes and opacities are plain numbers, so an older client that leaves them out sends
	// 0: on Free that means "as stored", so a save of the business name alone still works.
	pro := h.ProLooks(r.Context())
	stored := branding.Load(r.Context(), h.db)
	if !pro {
		if req.LogoHeight == 0 {
			req.LogoHeight = stored.LogoHeight
		}
		if req.LogoOpacity == 0 {
			req.LogoOpacity = stored.LogoOpacity
		}
		if req.BannerOpacity == 0 {
			req.BannerOpacity = stored.BannerOpacity
		}
	}
	if req.EmailHeader != nil {
		switch *req.EmailHeader {
		case "stacked", "artwork", "logo", "off":
		default:
			h.writeError(w, http.StatusBadRequest, "unsupported email header")
			return
		}
	}
	if req.BookingEffect != nil && *req.BookingEffect != "off" && *req.BookingEffect != "confetti" && *req.BookingEffect != "unicorns" && *req.BookingEffect != "both" {
		h.writeError(w, http.StatusBadRequest, "unsupported booking effect")
		return
	}
	if req.CancelEffect != nil && *req.CancelEffect != "off" && *req.CancelEffect != "sad" {
		h.writeError(w, http.StatusBadRequest, "unsupported cancellation effect")
		return
	}
	if req.PublicTheme != nil && *req.PublicTheme != "auto" && *req.PublicTheme != "light" && *req.PublicTheme != "dark" {
		h.writeError(w, http.StatusBadRequest, "unsupported public theme")
		return
	}
	if req.GlassTint != nil && (*req.GlassTint < 0 || *req.GlassTint > 100) {
		h.writeError(w, http.StatusBadRequest, "glass_tint must be between 0 and 100")
		return
	}
	var publicCopyJSON *string
	if req.PublicCopy != nil {
		current := h.loadBranding(r.Context()).PublicCopy
		defaults := branding.DefaultPublicCopy()
		for key, value := range *req.PublicCopy {
			if _, ok := defaults[key]; !ok {
				h.writeError(w, http.StatusBadRequest, "unknown public copy field")
				return
			}
			if len(value) > 500 {
				h.writeError(w, http.StatusBadRequest, "public copy fields must be 500 bytes or fewer")
				return
			}
			current[key] = strings.TrimSpace(value)
		}
		encoded, _ := json.Marshal(current)
		text := string(encoded)
		publicCopyJSON = &text
	}
	req.BusinessName = strings.TrimSpace(req.BusinessName)
	if len(req.BusinessName) > 200 {
		h.writeError(w, http.StatusBadRequest, "business name is too long")
		return
	}
	privacyURL, ok := validatedLegalURL(req.PrivacyURL)
	if !ok {
		h.writeError(w, http.StatusBadRequest, "privacy policy must be a full http(s) URL")
		return
	}
	termsURL, ok := validatedLegalURL(req.TermsURL)
	if !ok {
		h.writeError(w, http.StatusBadRequest, "terms link must be a full http(s) URL")
		return
	}
	req.FallbackLocale = strings.TrimSpace(req.FallbackLocale)
	if req.FallbackLocale == "" {
		req.FallbackLocale = i18n.DefaultCode
	}
	if i18n.Get(req.FallbackLocale) == nil {
		h.writeError(w, http.StatusBadRequest, "fallback_locale is not a supported language code")
		return
	}
	// Clamp logo height to a sane range; 0/omitted falls back to the small default.
	if req.LogoHeight <= 0 {
		req.LogoHeight = 28
	}
	if req.LogoHeight < 16 {
		req.LogoHeight = 16
	}
	if req.LogoHeight > 64 {
		req.LogoHeight = 64
	}
	// Clamp opacity to 20–100; 0/omitted falls back to fully opaque.
	if req.LogoOpacity <= 0 {
		req.LogoOpacity = 100
	}
	if req.LogoOpacity < 20 {
		req.LogoOpacity = 20
	}
	if req.LogoOpacity > 100 {
		req.LogoOpacity = 100
	}
	// Clamp banner opacity to 20–100; 0/omitted falls back to fully opaque.
	if req.BannerOpacity <= 0 {
		req.BannerOpacity = 100
	}
	if req.BannerOpacity < 20 {
		req.BannerOpacity = 20
	}
	if req.BannerOpacity > 100 {
		req.BannerOpacity = 100
	}
	if !pro {
		if field := changedProLook(stored, req.EmailHeader, req.PublicTheme, req.GlassTint, req.BookingEffect, req.CancelEffect,
			req.LogoHeight, req.LogoOpacity, req.BannerOpacity); field != "" {
			h.writeJSON(w, http.StatusForbidden, map[string]any{"error": proLookRefusal, "pro_setting": field})
			return
		}
	}
	if _, err := h.db.ExecContext(r.Context(), `
		UPDATE server_settings SET business_name = ?, logo_height = ?, logo_opacity = ?,
		       banner_opacity = ?, privacy_url = ?, terms_url = ?, fallback_locale = ?, booking_effect = COALESCE(?, booking_effect), cancel_effect = COALESCE(?, cancel_effect), hide_attribution = COALESCE(?, hide_attribution), public_theme = COALESCE(?, public_theme), public_copy = COALESCE(?, public_copy), group_times = COALESCE(?, group_times), email_header = COALESCE(?, email_header), glass_tint = COALESCE(?, glass_tint), updated_at = datetime('now')
		WHERE id = 1`, req.BusinessName, req.LogoHeight, req.LogoOpacity, req.BannerOpacity, privacyURL, termsURL, req.FallbackLocale, req.BookingEffect, req.CancelEffect, req.HideAttribution, req.PublicTheme, publicCopyJSON, req.GroupTimes, req.EmailHeader, req.GlassTint); err != nil {
		h.logger.ErrorContext(r.Context(), "branding settings: update", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.GetBranding(w, r)
}

// proLookRefusal is what a Free account is told when it tries to change a Pro look.
const proLookRefusal = "Your own logo, banner and look are part of Pro. Upgrade to change them; what you set before is kept."

// changedProLook names the first Pro look a request would change from what is stored, or
// "" when it changes none. Omitted fields (nil) change nothing.
func changedProLook(stored branding.Settings, emailHeader, theme *string, glass *int, booked, cancelled *string,
	logoHeight, logoOpacity, bannerOpacity int) string {
	switch {
	case emailHeader != nil && *emailHeader != stored.EmailHeader:
		return "email_header"
	case theme != nil && *theme != stored.PublicTheme:
		return "public_theme"
	case glass != nil && *glass != stored.GlassTint:
		return "glass_tint"
	case booked != nil && *booked != stored.BookingEffect:
		return "booking_effect"
	case cancelled != nil && *cancelled != stored.CancelEffect:
		return "cancel_effect"
	case logoHeight != stored.LogoHeight:
		return "logo_height"
	case logoOpacity != stored.LogoOpacity:
		return "logo_opacity"
	case bannerOpacity != stored.BannerOpacity:
		return "banner_opacity"
	}
	return ""
}

func (h *Handler) brandingDir() string { return filepath.Join(h.dataDir, "branding") }

// UploadBrandingLogo handles POST /v1/settings/branding/logo (admin).
// Accepts multipart/form-data with a "logo" file field (JPEG/PNG/GIF/WebP, ≤5 MB).
// Resized to fit 600×200 preserving aspect ratio, re-encoded as PNG (keeps
// transparency), and stored on the data volume.
func (h *Handler) UploadBrandingLogo(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if !h.ProLooks(r.Context()) { // spec step 2b: a new logo or banner is Pro; one stored before is kept
		h.writeJSON(w, http.StatusForbidden, map[string]any{"error": proLookRefusal, "pro_setting": "logo"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20+1024)
	if err := r.ParseMultipartForm(5 << 20); err != nil { // #nosec G120 -- bounded by the MaxBytesReader above; the body can't exceed ~5MB
		h.writeError(w, http.StatusBadRequest, "logo must be ≤5 MB")
		return
	}
	file, _, err := r.FormFile("logo")
	if err != nil {
		h.writeError(w, http.StatusBadRequest, "logo field required")
		return
	}
	defer file.Close()

	img, userMsg, err := decodeUploadedImage(file, "logo")
	if err != nil {
		h.logger.ErrorContext(r.Context(), "logo: read body", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if userMsg != "" {
		h.writeError(w, http.StatusBadRequest, userMsg)
		return
	}

	// Fit within 600×160, preserving aspect ratio; never upscale. Logos are not
	// square, so we don't crop server-side (the client does any cropping) — the
	// display height-constrains it to ~30px, and ~160px tall covers retina/larger
	// page display while keeping the file small. BestCompression trims size further.
	resized := imaging.Fit(img, 600, 160, imaging.Lanczos)
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, resized); err != nil {
		h.logger.ErrorContext(r.Context(), "logo: encode png", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	dir := h.brandingDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		h.logger.ErrorContext(r.Context(), "logo: mkdir", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	dest := filepath.Join(dir, "logo.png")
	tmp, err := os.CreateTemp(dir, "upload-*.png")
	if err != nil {
		h.logger.ErrorContext(r.Context(), "logo: create temp", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		tmp.Close() // #nosec G104 -- file already written/renamed by this point; nothing actionable
		if !committed {
			if rerr := os.Remove(tmpPath); rerr != nil && !os.IsNotExist(rerr) {
				h.logger.Warn("logo: cleanup temp file", "error", rerr, "path", tmpPath)
			}
		}
	}()
	if _, err := tmp.Write(out.Bytes()); err != nil {
		h.logger.ErrorContext(r.Context(), "logo: write temp", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := tmp.Close(); err != nil {
		h.logger.ErrorContext(r.Context(), "logo: close temp", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		h.logger.ErrorContext(r.Context(), "logo: rename", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	committed = true

	logoURL := fmt.Sprintf("%s?v=%d%s", logoServePath, time.Now().Unix(), h.orgParam("&"))
	if _, err := h.db.ExecContext(r.Context(),
		`UPDATE server_settings SET logo_url = ?, updated_at = datetime('now') WHERE id = 1`, logoURL); err != nil {
		h.logger.ErrorContext(r.Context(), "logo: update db", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]string{"logo_url": logoURL})
}

// DeleteBrandingLogo handles DELETE /v1/settings/branding/logo (admin).
func (h *Handler) DeleteBrandingLogo(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	_ = os.Remove(filepath.Join(h.brandingDir(), "logo.png"))
	if _, err := h.db.ExecContext(r.Context(),
		`UPDATE server_settings SET logo_url = '', updated_at = datetime('now') WHERE id = 1`); err != nil {
		h.logger.ErrorContext(r.Context(), "logo: delete db", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ServeBrandingLogo handles GET /branding/logo. Public — the logo is embedded in
// public pages and emails.
func (h *Handler) ServeBrandingLogo(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(h.brandingDir(), "logo.png")
	f, err := os.Open(path) // #nosec G304 -- "logo.png" is a literal; h.brandingDir() derives from the server's own dataDir config, never user input
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, path, fi.ModTime(), f)
}

// UploadBrandingBanner handles POST /v1/settings/branding/banner (admin).
// Accepts multipart/form-data with a "banner" file field (JPEG/PNG/GIF/WebP, ≤5 MB).
// Resized to fit 1600×800 preserving aspect ratio, re-encoded as PNG, and stored
// on the data volume. Unlike the logo, the banner is always displayed at 100%
// width, so it's resized larger to stay sharp at full-container width.
func (h *Handler) UploadBrandingBanner(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if !h.ProLooks(r.Context()) { // spec step 2b: a new logo or banner is Pro; one stored before is kept
		h.writeJSON(w, http.StatusForbidden, map[string]any{"error": proLookRefusal, "pro_setting": "banner"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20+1024)
	if err := r.ParseMultipartForm(5 << 20); err != nil { // #nosec G120 -- bounded by the MaxBytesReader above; the body can't exceed ~5MB
		h.writeError(w, http.StatusBadRequest, "banner must be ≤5 MB")
		return
	}
	file, _, err := r.FormFile("banner")
	if err != nil {
		h.writeError(w, http.StatusBadRequest, "banner field required")
		return
	}
	defer file.Close()

	img, userMsg, err := decodeUploadedImage(file, "banner")
	if err != nil {
		h.logger.ErrorContext(r.Context(), "banner: read body", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if userMsg != "" {
		h.writeError(w, http.StatusBadRequest, userMsg)
		return
	}

	resized := imaging.Fit(img, 1600, 800, imaging.Lanczos)
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, resized); err != nil {
		h.logger.ErrorContext(r.Context(), "banner: encode png", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	dir := h.brandingDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		h.logger.ErrorContext(r.Context(), "banner: mkdir", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	dest := filepath.Join(dir, "banner.png")
	tmp, err := os.CreateTemp(dir, "upload-*.png")
	if err != nil {
		h.logger.ErrorContext(r.Context(), "banner: create temp", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		tmp.Close() // #nosec G104 -- file already written/renamed by this point; nothing actionable
		if !committed {
			if rerr := os.Remove(tmpPath); rerr != nil && !os.IsNotExist(rerr) {
				h.logger.Warn("banner: cleanup temp file", "error", rerr, "path", tmpPath)
			}
		}
	}()
	if _, err := tmp.Write(out.Bytes()); err != nil {
		h.logger.ErrorContext(r.Context(), "banner: write temp", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := tmp.Close(); err != nil {
		h.logger.ErrorContext(r.Context(), "banner: close temp", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		h.logger.ErrorContext(r.Context(), "banner: rename", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	committed = true

	bannerURL := fmt.Sprintf("%s?v=%d%s", bannerServePath, time.Now().Unix(), h.orgParam("&"))
	if _, err := h.db.ExecContext(r.Context(),
		`UPDATE server_settings SET banner_url = ?, updated_at = datetime('now') WHERE id = 1`, bannerURL); err != nil {
		h.logger.ErrorContext(r.Context(), "banner: update db", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]string{"banner_url": bannerURL})
}

// DeleteBrandingBanner handles DELETE /v1/settings/branding/banner (admin).
func (h *Handler) DeleteBrandingBanner(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	_ = os.Remove(filepath.Join(h.brandingDir(), "banner.png"))
	if _, err := h.db.ExecContext(r.Context(),
		`UPDATE server_settings SET banner_url = '', updated_at = datetime('now') WHERE id = 1`); err != nil {
		h.logger.ErrorContext(r.Context(), "banner: delete db", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ServeBrandingBanner handles GET /branding/banner. Public — the banner is
// embedded in public pages and emails.
func (h *Handler) ServeBrandingBanner(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(h.brandingDir(), "banner.png")
	f, err := os.Open(path) // #nosec G304 -- "banner.png" is a literal; h.brandingDir() derives from the server's own dataDir config, never user input
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, path, fi.ModTime(), f)
}
