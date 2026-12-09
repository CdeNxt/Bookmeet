package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calnode/calnode/internal/featureflag"
)

// featureOn reports whether a major feature is switched on for a person. It only withholds:
// every caller still checks the person's role as before. Off when the switches cannot be read.
//
// With several organisations in one service, every organisation but the first has its flags
// set by the service operator (SetAccountFlags), for the whole account or, from the
// console's customer page, for one person. Nobody in the organisation can change them.
func (h *Handler) featureOn(ctx context.Context, userID string, k featureflag.Key) bool {
	if h.accountFlags != nil {
		// A person's own switch, which only the operator's console writes here
		// (SetPersonFlag), comes before the account's. The "everyone" row of this
		// organisation's own table is never consulted.
		if on, set := h.flags.Person(ctx, userID, k); set {
			return on
		}
		return h.accountFlags(ctx, k)
	}
	return h.flags.Enabled(ctx, userID, k)
}

// SetAccountFlags hands this organisation's feature flags to the service operator: f
// decides each flag for everyone in it.
func (h *Handler) SetAccountFlags(f func(ctx context.Context, k featureflag.Key) bool) {
	h.accountFlags = f
}

// InvalidateFlags drops the in-memory copy of this organisation's own switches.
func (h *Handler) InvalidateFlags() { h.flags.Invalidate() }

// flagsAreTheOperators refuses the owner's flag routes where the operator sets the flags.
func (h *Handler) flagsAreTheOperators(w http.ResponseWriter) bool {
	if h.accountFlags == nil {
		return false
	}
	h.writeError(w, http.StatusForbidden, "features for this account are switched on by BookMeet")
	return true
}

// telegramChatOf is the Telegram chat that tells or asks this person, when Telegram is
// switched on for them and they linked one. Every message the server starts on Telegram
// asks here first, so switching Telegram off for someone is the same as their having no
// chat: what would have gone there takes the no-Telegram path (the approval email).
func (h *Handler) telegramChatOf(ctx context.Context, userID string) (int64, bool) {
	if !h.featureOn(ctx, userID, featureflag.Telegram) {
		return 0, false
	}
	var chatID int64
	if h.db.QueryRowContext(ctx, `SELECT chat_id FROM telegram_links WHERE user_id = ?`, userID).Scan(&chatID) != nil {
		return 0, false
	}
	return chatID, true
}

// ── MCP: the assistant tools follow agent_assistant ─────────────────────────

// mcpAssistantToolNames are the tools the agent_assistant flag switches. For someone it is
// off for, they are left out of the tool list and a direct call is refused, so to their AI
// app the assistant does not exist. The plain booking tools are core and never flagged.
// TestMCPFlags_everyAssistantToolIsSwitched keeps this list complete.
var mcpAssistantToolNames = map[string]bool{
	"list_personal_links":       true,
	"get_personal_link":         true,
	"cancel_personal_link":      true,
	"check_personal_link_offer": true,
	"create_personal_link":      true,
	"book_for_guest":            true,
	"owner_approve":             true,
	"show_my_calendar":          true,
	"card_meeting_types":        true,
	"show_calendar":             true,
}

// mcpCallerUserID is who an MCP request acts for: the signed-in caller over HTTP, or the
// workspace owner on the local stdio transport (the same rule as mcpAssistantOwner).
func (h *Handler) mcpCallerUserID(ctx context.Context) string {
	if c, ok := mcpCallerFromContext(ctx); ok {
		return c.UserID
	}
	var id string
	_ = h.db.QueryRowContext(ctx, `SELECT id FROM users WHERE is_owner = 1 ORDER BY created_at LIMIT 1`).Scan(&id)
	return id
}

// mcpAssistantFlagOff is the refusal for a switched-off assistant tool.
const mcpAssistantFlagOff = "The BookMeet assistant is not switched on for this account."

// mcpFeatureFlags filters what an MCP request sees by the caller's flags.
func (h *Handler) mcpFeatureFlags(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case "tools/call":
			if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && mcpAssistantToolNames[p.Name] &&
				!h.featureOn(ctx, h.mcpCallerUserID(ctx), featureflag.AgentAssistant) {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: mcpAssistantFlagOff}}}, nil
			}
		case "tools/list":
			res, err := next(ctx, method, req)
			if err != nil {
				return res, err
			}
			lt, ok := res.(*mcp.ListToolsResult)
			if !ok || h.featureOn(ctx, h.mcpCallerUserID(ctx), featureflag.AgentAssistant) {
				return res, nil
			}
			kept := make([]*mcp.Tool, 0, len(lt.Tools))
			for _, t := range lt.Tools {
				if !mcpAssistantToolNames[t.Name] {
					kept = append(kept, t)
				}
			}
			out := *lt
			out.Tools = kept
			return &out, nil
		}
		return next(ctx, method, req)
	}
}

// ── the owner's page: GET and PUT /v1/feature-flags ─────────────────────────

type featureFlagPerson struct {
	ID      string                                `json:"id"`
	Name    string                                `json:"name"`
	Email   string                                `json:"email"`
	IsOwner bool                                  `json:"is_owner"`
	On      map[featureflag.Key]bool              `json:"on"`  // what is in force for them
	Set     map[featureflag.Key]featureflag.State `json:"set"` // their own switches
}

// requireWorkspaceOwner lets only the workspace owner through. Flags are the owner's, not
// every admin's: they decide what the whole installation can try.
func (h *Handler) requireWorkspaceOwner(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	user, ok := userFromContext(r.Context())
	if !ok {
		h.writeError(w, http.StatusUnauthorized, "unauthorized")
		return AuthUser{}, false
	}
	if !user.IsOwner {
		h.writeError(w, http.StatusForbidden, "only the workspace owner can change feature flags")
		return AuthUser{}, false
	}
	return user, true
}

// GetFeatureFlags handles GET /v1/feature-flags (owner only): every flag, the "everyone"
// switches, and for each person what is in force and what is set for them.
func (h *Handler) GetFeatureFlags(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireWorkspaceOwner(w, r); !ok {
		return
	}
	if h.flagsAreTheOperators(w) {
		return
	}
	ctx := r.Context()
	sw, err := h.flags.Current(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "feature flags: read", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, name, email, is_owner FROM users WHERE archived_at IS NULL
		ORDER BY is_owner DESC, name COLLATE NOCASE`)
	if err != nil {
		h.logger.ErrorContext(ctx, "feature flags: people", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer rows.Close()
	defs := featureflag.All()
	people := []featureFlagPerson{}
	for rows.Next() {
		p := featureFlagPerson{On: map[featureflag.Key]bool{}, Set: map[featureflag.Key]featureflag.State{}}
		if err := rows.Scan(&p.ID, &p.Name, &p.Email, &p.IsOwner); err != nil {
			h.logger.ErrorContext(ctx, "feature flags: people", "error", err)
			h.writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		people = append(people, p)
	}
	if err := rows.Err(); err != nil {
		h.logger.ErrorContext(ctx, "feature flags: people", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	for i := range people {
		for _, d := range defs {
			people[i].On[d.Key] = h.featureOn(ctx, people[i].ID, d.Key)
			if st, set := sw.People[d.Key][people[i].ID]; set {
				people[i].Set[d.Key] = st
			}
		}
	}
	h.writeJSON(w, http.StatusOK, map[string]any{
		"flags":    defs,
		"everyone": sw.Everyone,
		"people":   people,
	})
}

// PutFeatureFlag handles PUT /v1/feature-flags/{key} (owner only). Body:
// {"user_id": "<id>" or "" for everyone, "state": "on" | "off" | "forced_off" | "default"}.
// "default" clears the switch; "forced_off" (the kill switch) is for everyone only.
func (h *Handler) PutFeatureFlag(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.requireWorkspaceOwner(w, r)
	if !ok {
		return
	}
	if h.flagsAreTheOperators(w) {
		return
	}
	key := featureflag.Key(r.PathValue("key"))
	if _, known := featureflag.Lookup(key); !known {
		h.writeError(w, http.StatusNotFound, "no such feature flag")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var req struct {
		UserID string `json:"user_id"`
		State  string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	st := featureflag.State(req.State)
	if req.State == "default" {
		st = ""
	}
	ctx := r.Context()
	if req.UserID != "" {
		var n int
		if err := h.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM users WHERE id = ? AND archived_at IS NULL`, req.UserID).Scan(&n); err != nil || n == 0 {
			h.writeError(w, http.StatusNotFound, "no such person")
			return
		}
	}
	switch err := h.flags.Set(ctx, key, req.UserID, st, owner.ID); {
	case errors.Is(err, featureflag.ErrInvalid):
		h.writeError(w, http.StatusBadRequest, "state must be on, off or default; forced_off is for everyone only")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "feature flags: set", "error", err)
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.logger.InfoContext(ctx, "feature flag changed", "flag", key, "user_id", req.UserID, "state", req.State, "by", owner.ID)
	h.GetFeatureFlags(w, r)
}
