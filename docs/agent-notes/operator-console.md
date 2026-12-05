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
- **Only the owner of organisation 1 is the operator, and no admin there can become them.**
  `OperatorsSettings` keeps the settings that could be used for it (the mail server, scripts
  on public pages, stored keys) to the owner. See `organisations.md`.
- **Web admin only.** `NotForSupport` refuses a support session everything that would
  outlive it or leave the web admin: API keys, passwords, the Telegram link, ownership,
  deleting a user, revoking sessions, invitations, roles, restoring a user, creating or
  changing a webhook, the mail, storage and assistant (bot token) settings, a CalDAV
  calendar, a personal link's address (it outlives the hour), and disconnecting an AI app
  or Telegram. Signing out, or anything that deletes the person's sessions (revoking them,
  a password change, an admin setting the password, a password reset), ends the session and
  writes the end to the log (`OnSupportEnd`): **code that deletes `sessions` rows collects
  `supportSessionsOf` first and calls `noteSupportEnded` after** (review note 17.6). `sessionUser` does not accept a support session, so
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

## Invitations (1.41)

How someone outside gets an account of their own before sign-up exists: the operator makes an
invitation in the console and passes the link on themself. Code: `internal/orgs/invitations.go`.
- `GET` and `POST /v1/console/invitations`, `POST /v1/console/invitations/withdraw`: operator
  only, as every console route. `GET` and `POST /join/{token}` are public and are the manager's
  own routes (no organisation is chosen, no entry in `routeRules`).
- The invitation fixes the **email address**; the person chooses a name, an account name and a
  password, and cannot change the address. So nobody gets an account under an address the
  operator did not vouch for. An address that already signs in anywhere is refused.
- The link is the credential. 32 random bytes, kept only as a SHA-256 (`account_invitations`
  in the central database), shown once, single use, 14 days, can be withdrawn (the row stays).
  The page sends no referrer, is never cached and loads nothing from elsewhere.
- Accepting runs `orgs.Create`, one at a time (`joinMu`), then `Reload`. The invitation is
  taken before the account is made and given back if making it fails. Joining does not sign
  the browser in: the person signs in on the ordinary page.
- **BookMeet sends no email about an invitation.** Sending the link is the operator's act.
- No model, agent or API key can make an invitation: the console needs the operator's own
  browser session.

