# Step 5b: settings regrouping (1.64.0)

Built on `billing` (5a and step 3), so it ships with them. Staging: `staging/settings-groups`.

## The one list
`frontend/src/lib/settings-sections.json`: section, path, label, hint, who (everyone, admin,
owner), hosted (any, only, never), plan, and the API each page needs. Read by:
- the laptop side column and the phone list (`settings-nav.ts`);
- `internal/orgs/settings_sections_test.go`: every listed API is a route, every section has a
  page, and for each section a hosted owner, a member and the operator's owner get 403 or 200
  as the list says;
- `frontend/scripts/proof-settings-groups.mjs` (the browser walk below).

## Layout (Maya's changes of 15:15 applied)
- Your account: Plan, Profile, Notifications.
- Calendars and apps: Calendars (`/settings/calendars`, was `/calendar`); Connected apps
  (`/settings/apps`, was `/connections`): Claude/ChatGPT, then Zoom, Telegram and Send from my
  Gmail, each only where it can be used.
- Booking page (was Branding; "Orchestratr" placeholder gone), Assistant, Tracking.
- Platform, operator only: Email, Google OAuth, Zoom app, Storage, Payments, AI model, Feature flags.
- Sidebar keeps Calendar and Connected apps, pointing to the new addresses (Jason at step 7).
- Assistant: admins of their own install get the on switch and exceptions. A hosted admin has
  no on switch; the row shows only while their assistant is active, with the exceptions switch.
- Telegram's connect card is in Connected apps, shown when a bot is connected and Telegram is
  on for that person; Notifications' "Connect Telegram to get these" leads there, and so does
  Assistant.
- Sign-in returns (Google, Microsoft, Zoom, Gmail) go to the new pages; the old addresses
  forward with their query.
- Server messages that named "Settings → AI" for the exceptions switch now say
  "Settings → Assistant", and only to someone whose menu has it.

## Bot key check (Maya, 15:15)
Confirmed: `PATCH /v1/settings/assistant` only checked for an admin, so a hosted admin could
set or remove a bot key and write the on switch. Test first
(`TestHosted_assistantBotAndSwitchAreRefused`, failed 10 ways), then fixed: both refused 403,
exceptions still allowed. Production (1.58.0, c25c221) has the same code.

## Browser walk (every check passed)
Phone list and laptop side column exactly match the list for: hosted Free, hosted Pro, hosted
with assistant on, operator, member. Every listed section opens from the list with its heading
and Back returns. Every hidden section's API is refused (403) in the browser. Old addresses
land, query kept: `/calendar?connected=true`, `?limit=calendars`, `?zoom=connected` (to Connected
apps), `/connections`, `/settings/branding`. Hosted Assistant has the exceptions switch, no on
switch, and a bot key is refused. Notifications' Telegram prompt opens Connected apps with
"Connect my Telegram".

## Shots (phone and laptop, light and dark)
01-03 phone list as hosted, operator, member; 04 Calendars; 05 Connected apps with Telegram;
06 Booking page; 07 Assistant (hosted); 08 Assistant (operator); 09 Notifications with the
Telegram prompt; 10 AI model (operator, laptop).
The hosted shots are taken with its assistant on, so its list has Assistant.

## Tests
`go test ./internal/...` all pass; vitest `settings-nav.test.ts` 14 pass; `pnpm check` clean.
