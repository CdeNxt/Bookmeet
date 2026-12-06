package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/calnode/calnode/internal/featureflag"
	"github.com/calnode/calnode/internal/zoom"
)

// SetZoomSecretToken sets the Zoom app's Secret Token, which Zoom signs its calls with.
// Empty leaves POST /v1/zoom/deauthorized answering 404.
func (h *Handler) SetZoomSecretToken(token string) { h.zoomSecretToken = token }

// SetZoomRemoveEverywhere hands the removal of a Zoom user to whoever can reach every
// organisation's database (internal/orgs). One Zoom account may be connected in several.
func (h *Handler) SetZoomRemoveEverywhere(f func(ctx context.Context, zoomUserID string) int64) {
	h.zoomRemoveEverywhere = f
}

// zoomFor is the Zoom client for things a person chooses to do with Zoom: connecting it,
// and picking Zoom as a meeting type's location. Nil when there is no Zoom app or the
// `zoom` flag is off for this person.
//
// Booking, moving and cancelling use getZoom directly and are never flagged: a meeting
// type that is already on Zoom, with its host connected, keeps getting its meetings
// whatever the flag says (feature-flags.md: booking itself is never flagged).
func (h *Handler) zoomFor(ctx context.Context, userID string) *zoom.Client {
	zc := h.getZoom()
	if zc == nil || !h.featureOn(ctx, userID, featureflag.Zoom) {
		return nil
	}
	return zc
}

// RemoveZoomUser deletes this organisation's connections for a Zoom user and returns how
// many there were. Called for every organisation when Zoom says the person removed the app.
func (h *Handler) RemoveZoomUser(ctx context.Context, zoomUserID string) int64 {
	zc := h.getZoom()
	if zc == nil {
		return 0
	}
	n, err := zc.RemoveZoomUser(ctx, zoomUserID)
	if err != nil {
		h.logger.ErrorContext(ctx, "zoom deauthorized: remove connection", "error", err)
		return 0
	}
	return n
}

// zoomSignatureMaxAge is how old a signed call from Zoom may be. Zoom signs the time it
// sent the call, so an old one is a replay.
const zoomSignatureMaxAge = 5 * time.Minute

// validZoomSignature checks Zoom's signature on a call: HMAC-SHA256, keyed with the app's
// Secret Token, over "v0:{x-zm-request-timestamp}:{raw body}", sent as "v0=<hex>" in
// x-zm-signature.
func validZoomSignature(secretToken, timestamp, signature string, body []byte, now time.Time) bool {
	if secretToken == "" || timestamp == "" || signature == "" {
		return false
	}
	secs, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	// Zoom has sent this header in seconds and in milliseconds.
	if secs > 1e12 {
		secs /= 1000
	}
	if age := now.Sub(time.Unix(secs, 0)); age > zoomSignatureMaxAge || age < -zoomSignatureMaxAge {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secretToken))
	mac.Write([]byte("v0:" + timestamp + ":"))
	mac.Write(body)
	want := "v0=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(signature))
}

// ZoomDeauthorized handles POST /v1/zoom/deauthorized: Zoom's notice that a person removed
// BookMeet's Zoom app. It is public and trusted only by Zoom's signature. The person's
// Zoom connection (their tokens and Zoom user id) is deleted in every organisation; their
// meeting types and bookings are their own BookMeet data and stay.
//
// It also answers Zoom's check of the address (endpoint.url_validation), which Zoom sends
// before it accepts the URL.
func (h *Handler) ZoomDeauthorized(w http.ResponseWriter, r *http.Request) {
	if h.zoomSecretToken == "" {
		h.writeError(w, http.StatusNotFound, "not found")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if !validZoomSignature(h.zoomSecretToken, r.Header.Get("x-zm-request-timestamp"), r.Header.Get("x-zm-signature"), body, time.Now()) {
		h.writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	var ev struct {
		Event   string `json:"event"`
		Payload struct {
			PlainToken string `json:"plainToken"`
			UserID     string `json:"user_id"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	switch ev.Event {
	case "endpoint.url_validation":
		mac := hmac.New(sha256.New, []byte(h.zoomSecretToken))
		mac.Write([]byte(ev.Payload.PlainToken))
		h.writeJSON(w, http.StatusOK, map[string]string{
			"plainToken":     ev.Payload.PlainToken,
			"encryptedToken": hex.EncodeToString(mac.Sum(nil)),
		})
		return
	case "app_deauthorized":
		// The signature was made with this app's own Secret Token, so the notice is about
		// this app; the client id in it is not checked again.
		var removed int64
		if h.zoomRemoveEverywhere != nil {
			removed = h.zoomRemoveEverywhere(r.Context(), ev.Payload.UserID)
		} else {
			removed = h.RemoveZoomUser(r.Context(), ev.Payload.UserID)
		}
		h.logger.InfoContext(r.Context(), "zoom deauthorized: connection removed", "connections", removed)
	}
	h.writeJSON(w, http.StatusOK, map[string]any{})
}
