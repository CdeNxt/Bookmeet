# Feature flags (Bookmeet)

Per-person switches for the major features, so a feature can go live switched off, be tried
by the owner alone, then by chosen people, then by everyone, without a release. Owner's spec:
`SPEC-flags-and-agent-first` in the vault (approved 2026-12-02).

Code: `internal/featureflag` (the list of flags, the store, the order of switches),
`internal/handler/feature_flags.go` (the checks, the MCP filter, the owner's API), the admin
page `frontend/src/routes/settings/feature-flags`. Table: `feature_flag_overrides` (00093).

- **A flag only withholds.** It is never a permission: every feature still checks the
  caller's role on the server. No MCP tool, agent or model output can change a flag; only the
  workspace owner, through `PUT /v1/feature-flags/{key}`.
- **Order:** the "everyone" kill switch (`forced_off`) beats everything; then the person's
  own switch; then the "everyone" switch; then the default, which is on for the workspace
  owner and otherwise the flag's own default. Unreadable switches read as off.
- **The owner's default is on** so they try every beta first. Under option C (one service,
  many organisations) this must become the service operator, not each organisation's owner.
- **Booking itself is never flagged:** the booking pages, event types, calendars and the
  plain MCP booking tools. A flag mistake must never stop people booking.
- **Who a check is for:** the MCP caller (or the workspace owner on stdio) for the assistant
  tools; the linked user for Telegram; the link's owner for the guest chat; the event type's
  owner for book-by-chat; the booking's host for the notetaker.
- **A new major feature gets a flag,** checked at every way in (admin page, API, MCP tool,
  webhook, background job), with an off and an on test.
- **Assistant tools:** `mcpAssistantToolNames` lists what `agent_assistant` switches. Off,
  they are left out of `tools/list` and a direct call is refused
  (`mcpFeatureFlags`, a receiving middleware added last in `MCPServer`).
  `TestMCPFlags_everyAssistantToolIsSwitched` fails on a new assistant tool not in the list.
- **Telegram:** every message the server starts goes through `telegramChatOf`, and every
  incoming chat through `telegramLinkedUser`, which both check the flag. Off is the same as
  having no chat, so decisions take the approval email instead. Never query
  `telegram_links` for a send without them.
- **Guest chat off** keeps the personal link page (times, picking, what the guest writes is
  passed on) and only skips the model (`plinkSession.model`).
- The install-wide switches in Settings (assistant on, notetaker on, the AI model) still
  apply; flags narrow them per person.
