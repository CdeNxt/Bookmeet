package handler

import "net/http"

// A hosted account is an organisation on the shared service that is not the operator's own
// (every organisation but the first). What the service provides for everyone (the Google
// app, the mail sender, video, storage, payments, the AI key) is the operator's to set, so
// a hosted account neither sees those settings nor reaches their routes. API keys,
// webhooks and adding members are closed to it for now as well (the owner's 1.28 spec,
// part B). Menus hide these; this file is what refuses them.

// SetHosted marks this organisation as a hosted account.
func (h *Handler) SetHosted(on bool) { h.hostedAccount = on }

// PlatformOnly refuses a route to a hosted account. It goes inside RequireAuth.
func (h *Handler) PlatformOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.hostedAccount {
			h.writeError(w, http.StatusForbidden, "this is set by BookMeet for every account")
			return
		}
		next(w, r)
	}
}
