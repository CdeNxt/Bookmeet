# The operator's console and "Sign in as"

The one place that looks across organisations. Owner's spec: `SPEC-1.28-and-friend-readiness`
(Part B) in the vault. Code: `internal/orgs/console.go` (routes, central log),
`internal/handler/support.go` (what one organisation answers and the session itself),
`frontend/src/routes/console`, `frontend/src/lib/components/support-banner.svelte`.

**Two doors for now.** The console's own door, over Tailscale (Part F, "F-access", below),
is where the console is going. The console inside the customer app (the rest of this file)
keeps working unchanged until Part F is finished, and is removed then.

## The console's own door, over Tailscale (F-access)

Code: `internal/orgs/console_tailnet.go`, tests `console_tailnet_test.go`, start-up
`startConsole` in `cmd/calnode/organisations.go`, serving `entrypoint.sh`.

- `BOOKMEET_CONSOLE=tailnet` opens a **second listener on `127.0.0.1` only**
  (`BOOKMEET_CONSOLE_PORT`, 3001 unless set). Unset: no listener, and nothing else changes.
  It needs organisations (`BOOKMEET_ORGANISATIONS=off` or demo mode: no console).
- It serves the console and nothing else: `GET /` (to `/admin/console`), `GET /admin/console`
  (the admin app's page, marked as the console), `GET /admin/_app/…` and `/admin/favicon.svg`
  (real built files only, no page fallback), `GET /v1/console/whoami`,
  `GET /v1/console/organisations`, `GET /v1/console/support/log`. No sign-in, no other `/v1`,
  no MCP, no booking pages. **This step only reads.** "Sign in as", invitations and features
  are still in the customer app's console.
- **Who:** each request must carry exactly one `Tailscale-User-Login` header whose value
  (lower-cased, trimmed) is `BOOKMEET_OPERATOR_EMAIL` or one of the comma-separated
  `BOOKMEET_CONSOLE_LOGINS`. Everyone else gets a plain 404 for every address, built files
  included. Adding a second person is that variable and a restart, no code.
  `tailscale serve` removes any `Tailscale-User-*` header a caller sent and sets its own;
  it sets none for a tagged device, so a tagged device gets 404.
- **The header is trusted only on that listener.** Nothing on the public listener reads it
  (`TestConsoleDoor_publicListenerIgnoresTheHeader`). **Never forward anything but
  `tailscale serve` to the console's port, never bind it to another address, and never read
  a `Tailscale-*` header in a handler the public router can reach.** Whoever can open a
  connection to the port on the machine itself can name any login: that is the machine's
  own processes and `fly ssh`, as for the database file.
- **No session, no cookie.** The header on each request is the identity. `Cookie`,
  `Authorization` and `X-API-Key` are taken off the request before a handler sees it, so a
  customer session, an API key, an AI-app token and a "Sign in as" session are never read
  there, and nothing the console answers sets a cookie. If a later step needs a console
  session, it must be a cookie the customer app never accepts.
- **Requests from other sites.** Identity is ambient, so anything but `GET`/`HEAD` must
  carry `Origin` with the same host as the request and `X-BookMeet-Console: 1`
  (`consoleOwnRequest`), or it is refused with 403. `GET` routes must change nothing; a
  test walks them and compares both organisations' databases. `api.ts` adds the header when
  the page is the console.
- **Headers:** `Cache-Control: no-store`, `X-Frame-Options: DENY`, `frame-ancestors 'none'`,
  `nosniff`, no referrer, same-origin resource and opener policies. The page's policy is
  `default-src 'none'` with only its own files, and its one inline start-up script by hash
  (computed from the built page at start-up). Links to other sites (the web font) are taken
  out of the page there. Styles keep `'unsafe-inline'`: components set style attributes.
- **A new route** goes in `tailnetRoutes` through `tailnetRoute` (which hands the handler
  the Tailscale login, and refuses a request that did not come through the door), and in
  `tailnetInventory` in the test, which fails otherwise. A route that changes something also
  needs its own test of who may and what it writes.
- **The operator log records the Tailscale login.** Handlers get it as `operator`
  (`consoleSignInAs` and the rest already take it), so when actions move to this door,
  `support_log.operator` is the login of whoever acted, not the configured address. Every
  request let in is logged with the login (`console: request`), every refusal with the
  login it claimed (`console: refused`).
- **The page** is the same built admin app. The server puts
  `<meta name="bookmeet-console">` in the page it serves there; `$lib/console-door.ts` reads
  it and the layout then draws only the console (no navigation, no sign-in, no call to the
  customer app). It is a hint for what to draw. The listener authorises every request.
- **On Fly** (`entrypoint.sh`, `TAILSCALE_SERVE`): staging keeps the app on 443 and adds the console on 8443
  (`app+console`). **Production is not switched on yet**: its `fly.toml` gets `TAILSCALE=1`,
  `BOOKMEET_CONSOLE=tailnet`, `TAILSCALE_HOSTNAME=bookmeet-console` and `TAILSCALE_SERVE=console`
  (the console on 443 and nothing else) only once the owner has approved the tailnet side. `tailscale serve reset` runs first on every
  start, because settings made with `--bg` are kept in the state directory. Without
  `TAILSCALE_AUTHKEY` nothing joins. The tailnet's own access rules decide who can reach
  the node at all; the login list is the second lock, not the only one.
- Not checked on a real tailnet by the session that built it: see the pull request.

## Who the operator is (the console inside the customer app)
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

