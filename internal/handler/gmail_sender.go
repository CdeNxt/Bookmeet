package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/calnode/calnode/internal/featureflag"
	"github.com/calnode/calnode/internal/gcal"
	"github.com/calnode/calnode/internal/mailer"
)

// Send from my Gmail: an owner connects their own Gmail, with Gmail's send-only
// permission, and their guests' confirmations, reschedules and cancellations go out from
// their address. Nothing is read. If a send fails, or the Gmail is disconnected, the email
// goes from this organisation's ordinary mailer (the BookMeet sender on the shared
// service). Account emails (sign-in, password, approvals) never go this way.

// gmailState is the provider name the shared Google callback sees in the OAuth state.
const gmailState = "gmail"

// gmailClient is the Google client that sends, or nil when Google is not configured.
func (h *Handler) gmailClient() *gcal.Client {
	svc := h.getCal()
	if svc == nil {
		return nil
	}
	c, _ := svc.Provider("google").(*gcal.Client)
	return c
}

// gmailSendFor is the Google client if userID may send from their Gmail, else nil.
func (h *Handler) gmailSendFor(ctx context.Context, userID string) *gcal.Client {
	if userID == "" || h.demoMode || !h.featureOn(ctx, userID, featureflag.SendFromGmail) {
		return nil
	}
	return h.gmailClient()
}

// guestMailer is what sends a guest's email for a booking hosted by hostID: the host's own
// Gmail when they connected one, with this organisation's mailer behind it.
func (h *Handler) guestMailer(ctx context.Context, hostID string) mailer.Mailer {
	c := h.gmailSendFor(ctx, hostID)
	if c == nil {
		return h.mailer
	}
	s, err := c.GmailSenderOf(ctx, hostID)
	if err != nil || s == nil {
		return h.mailer
	}
	var name string
	_ = h.db.QueryRowContext(ctx, `SELECT name FROM users WHERE id = ?`, hostID).Scan(&name)
	return &mailer.Fallback{
		First:  &gmailMailer{client: c, userID: hostID, from: s.Email, fromName: name},
		Then:   h.mailer,
		Logger: h.logger,
		Name:   "the host's Gmail",
	}
}

// gmailMailer sends as one user's connected Gmail.
type gmailMailer struct {
	client         *gcal.Client
	userID         string
	from, fromName string
}

func (g *gmailMailer) Send(ctx context.Context, msg mailer.Message) error {
	raw, err := mailer.BuildRaw(g.from, g.fromName, msg)
	if err != nil {
		return err
	}
	return g.client.GmailSend(ctx, g.userID, raw)
}

// GmailStatus handles GET /v1/gmail/status: whether the signed-in user can and does send
// from their Gmail.
func (h *Handler) GmailStatus(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	out := map[string]any{"available": false, "connected": false, "email": "", "needs_reconnect": false}
	c := h.gmailSendFor(r.Context(), user.ID)
	if c == nil {
		h.writeJSON(w, http.StatusOK, out)
		return
	}
	out["available"] = true
	s, err := c.GmailSenderOf(r.Context(), user.ID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "gmail status", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if s != nil {
		out["connected"], out["email"], out["needs_reconnect"] = true, s.Email, s.LastError == "reconnect"
	}
	h.writeJSON(w, http.StatusOK, out)
}

// ConnectGmail handles GET /v1/gmail/connect: sends the browser to Google's page for the
// send-only permission. It comes back through the calendar callback, which Google already
// knows as this service's address.
func (h *Handler) ConnectGmail(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	c := h.gmailSendFor(r.Context(), user.ID)
	if c == nil {
		h.writeError(w, http.StatusNotFound, "not found")
		return
	}
	state, err := c.EncryptState(gmailState + stateSep + user.ID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "gmail connect: encrypt state", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	http.Redirect(w, r, c.GmailAuthURL(state), http.StatusFound) // #nosec G710 -- Google's own fixed authorize endpoint; only our encrypted state is appended
}

// gmailCallback finishes ConnectGmail, from the shared Google callback.
func (h *Handler) gmailCallback(w http.ResponseWriter, r *http.Request, userID string) {
	back := h.baseURL + "/admin/settings/notifications?gmail="
	if !h.sameBrowser(w, r, userID) {
		return
	}
	if u, ok := userFromContext(r.Context()); ok && u.SupportBy != "" {
		h.writeError(w, http.StatusForbidden, "not available while signed in as someone by BookMeet support")
		return
	}
	c := h.gmailSendFor(r.Context(), userID)
	if c == nil {
		h.writeError(w, http.StatusNotFound, "not found")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		h.writeError(w, http.StatusBadRequest, "missing code")
		return
	}
	if _, err := c.GmailExchange(r.Context(), userID, code); err != nil {
		if errors.Is(err, gcal.ErrGmailNotGranted) {
			http.Redirect(w, r, back+"not_allowed", http.StatusFound)
			return
		}
		h.logger.ErrorContext(r.Context(), "gmail callback: exchange", "error", err, "user_id", userID)
		http.Redirect(w, r, back+"failed", http.StatusFound)
		return
	}
	http.Redirect(w, r, back+"connected", http.StatusFound)
}

// DisconnectGmail handles DELETE /v1/gmail/connection. Open whatever the flag says, so a
// connection can always be removed.
func (h *Handler) DisconnectGmail(w http.ResponseWriter, r *http.Request) {
	user, _ := userFromContext(r.Context())
	if c := h.gmailClient(); c != nil {
		if err := c.GmailDisconnect(r.Context(), user.ID); err != nil {
			h.logger.ErrorContext(r.Context(), "gmail disconnect", "error", err)
			h.writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
