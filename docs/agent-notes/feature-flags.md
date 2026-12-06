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
- **The owner's default is on** so they try every beta first. That holds in organisation 1
  only (the operator's own).
- **Every other organisation: account flags, set by the operator (1.30).** With several
  organisations in one service, an organisation other than the first has its flags decided
  by the operator. `featureOn` reads the person's own switch first, **which only the
  console writes there** (`SetPersonFlag`, from the customer's page; "Follow account"
  removes it), then asks `accountFlags`, which the manager wires to the central table
  `account_flags` (`internal/orgs/flags.go`): the organisation's own row, else the "all
  accounts" row (`org_id` 0), else the flag's default in code. The "everyone" row of the
  organisation's own table is never read there. Only the console changes any of it
  (`GET`/`PUT /v1/console/flags` and `PUT /v1/console/customers/{id}/people/{user}/flags`,
  on the console's own listener); the organisation's own
  `GET`/`PUT /v1/feature-flags` answer 403 and its Feature flags page is hidden
  (`hosted_account` in `/v1/users/me`). "All accounts" also removes each account's own row,
  so a bulk change reaches every organisation and those created later. A new flag: say in
  `TestFlags_newOrganisationStartsWithTheDefaults` what a new organisation gets, and keep
  anything that spends BookMeet's AI key off by default.
- **Booking itself is never flagged:** the booking pages, event types, calendars and the
  plain MCP booking tools. A flag mistake must never stop people booking.
- **Who a check is for:** the MCP caller (or the workspace owner on stdio) for the assistant
  tools; the linked user for Telegram; the event type's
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
- The `guest_chat` flag went with Live Chat in 1.28 (`docs/parked/live-chat.md`). A stored
  switch for it is ignored.
- The install-wide switches in Settings (assistant on, notetaker on, the AI model) still
  apply; flags narrow them per person.

- **`links_chat`** (1.39.0): the chat on the admin's Personal links page. Checked by
  `linksChatOn` on all three of its routes; it also needs `agent_assistant` and an AI model.

- **`zoom`** (1.48.0): connecting Zoom and choosing Zoom as a meeting type's location.
  Checked through `zoomFor(ctx, userID)` in `ConnectZoom`, `ZoomStatus`, `validateLocation`,
  `smartDefaultLocation` and `locationOptions`. Off looks like no Zoom app at all. **Booking,
  moving and cancelling call `getZoom()` and are not flagged**: a meeting type already on
  Zoom keeps getting its meetings, and `DELETE /v1/zoom` always works. Default off; on for
  the owner of organisation 1.

## A flag held back from the owner
`Def.OffForOwner` (only `send_from_gmail` today) switches off the owner's early access: for
a feature that cannot work until something outside BookMeet is set up. It is still switched
on per person, for everyone, or per account from the console, like any other flag.
