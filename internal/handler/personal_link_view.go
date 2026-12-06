package handler

import (
	"encoding/json"
	"net/http"
	"strings"
)

// The Personal links page shows links by where they stand: still open, booked, or past
// (cancelled, ran out, replaced). Which of those a person wants to see is theirs, kept on
// their own user row, so it is the same on their phone and their laptop and nobody else's
// choice touches it.

// linksViewGroups are the groups a person can switch on, in the order the page shows them.
var linksViewGroups = []string{"open", "booked", "past"}

// defaultLinksView is what someone who has never chosen sees: past links out of the way.
var defaultLinksView = []string{"open", "booked"}

// linksViewOf reads a stored choice. Anything unknown in it is dropped, and a choice with
// nothing left is the usual view, so a bad row can never empty the page.
func linksViewOf(stored string) []string {
	return cleanLinksView(strings.Split(stored, ","))
}

// cleanLinksView keeps the known groups, once each, in the page's order.
func cleanLinksView(chosen []string) []string {
	on := map[string]bool{}
	for _, g := range chosen {
		on[strings.TrimSpace(g)] = true
	}
	out := make([]string, 0, len(linksViewGroups))
	for _, g := range linksViewGroups {
		if on[g] {
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), defaultLinksView...)
	}
	return out
}

// linksViewFor is the signed-in person's saved view.
func (h *Handler) linksViewFor(r *http.Request, userID string) []string {
	var stored string
	if err := h.db.QueryRowContext(r.Context(), `SELECT personal_links_view FROM users WHERE id = ?`, userID).Scan(&stored); err != nil {
		h.logger.WarnContext(r.Context(), "personal links: read saved view", "error", err)
	}
	return linksViewOf(stored)
}

// SetPersonalLinksView handles PUT /v1/personal-links/view: the signed-in person saves which
// groups of links they want to see. It changes their own row only.
func (h *Handler) SetPersonalLinksView(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		h.writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	var req struct {
		View []string `json:"view"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	known := map[string]bool{}
	for _, g := range linksViewGroups {
		known[g] = true
	}
	if len(req.View) == 0 {
		h.writeError(w, http.StatusBadRequest, "choose at least one of open, booked, past")
		return
	}
	for _, g := range req.View {
		if !known[g] {
			h.writeError(w, http.StatusBadRequest, "view can only hold open, booked and past")
			return
		}
	}
	view := cleanLinksView(req.View)
	if _, err := h.db.ExecContext(r.Context(), `UPDATE users SET personal_links_view = ? WHERE id = ?`,
		strings.Join(view, ","), user.ID); err != nil {
		h.logger.ErrorContext(r.Context(), "personal links: save view", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"view": view})
}
