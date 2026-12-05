# The operator's console and "Sign in as"

The one place that looks across organisations. Owner's spec: `SPEC-1.28-and-friend-readiness`
(Part B) in the vault. Code: `internal/orgs/console.go` (routes, central log),
`internal/handler/support.go` (what one organisation answers and the session itself),
`frontend/src/routes/console`, `frontend/src/lib/components/support-banner.svelte`.

## Who the operator is
- One person, named by `BOOKMEET_OPERATOR_EMAIL` (a Fly secret; never in the repository).
  Unset means there is no operator and the console does not exist.
- They must be signed in to **organisation 1** as its **owner**, in a **browser session of
  their own**. `handler.Operator` is the one check. An API key, an AI-app token and a
  "Sign in as" session never count, so no agent or model reaches the console.
- Everyone else gets 404 from every console route, the same as a page that is not there.
- Only `internal/orgs` sets the operator (`SetOperator`, on organisation 1 alone). With
  `BOOKMEET_ORGANISATIONS=off` there is no console.

## Routes (the manager's own, not in an organisation's route table)
`GET /v1/console/organisations`, `GET /v1/console/support/log`, `POST /v1/console/support`,
`POST /v1/console/support/end`. They are registered in `consoleRoutes`, before an
organisation is chosen, so they need no entry in `routeRules`. A new console route goes
there, behind the `operator` wrapper, with a case in `console_test.go` that everyone else
is refused.

The console never opens an organisation's database. It asks the organisation's handler
(`Summary`, `StartSupportSession`, `EndSupportSession`), which answers from its own.

## "Sign in as"
- It is an ordinary row in **that organisation's** `sessions` table with `support_by` set
  (migration 00097). Every request is then authorised as that user by that organisation's
  handler, against that database alone. It cannot read another organisation.
- 60 minutes (`SupportSessionLength`), never renewed.
- The operator's own session id is kept in the `bookmeet_operator` cookie meanwhile.
  `POST /v1/console/support/end` deletes the support session, writes the end to the log and
  puts the operator's session back, after checking it still is the operator's.
- **Web admin only.** `NotForSupport` refuses a support session everything that would
  outlive it or leave the web admin: API keys, passwords, the Telegram link, ownership,
  deleting a user, revoking sessions, invitations, roles, restoring a user, creating or
  changing a webhook, the mail, storage and assistant (bot token) settings, and a CalDAV
  calendar. Signing out, or anyone revoking the person's sessions, ends the session and
  writes the end to the log (`OnSupportEnd`). `sessionUser` does not accept a support session, so
  connecting an AI app, a calendar or Zoom, joining a room as host and approving by email
  all ask for the person's own browser. **A new route that mints a credential, or acts as
  the person outside the admin, gets `NotForSupport`.**
- Start and end are rows in `support_log` in the central database: operator, organisation,
  user, times, and a hash of the session id (never the id). A start that cannot be logged
  does not happen. A session that ran out shows as "expired" in the log.
- `GET /v1/users/me` carries `support: {by, organisation}`; the layout shows the banner on
  every page from it. `operator: true` shows the Console menu item; it is a hint, not a
  permission.

## What the operator can see
Through "Sign in as": everything that user can see in the web admin (their settings,
bookings, guests' names and emails, calendar connection status). Not their passwords, not
their AI apps or Telegram, and not another account while signed in to one.

## Features per account (1.30)

The console's Features section switches the major features for one account or for all of
them: `GET` and `PUT /v1/console/flags`, operator only, in `internal/orgs/flags.go`. The
rules are in `feature-flags.md`. Organisation 1 is not listed: its flags are per person, on
its own Feature flags page.
