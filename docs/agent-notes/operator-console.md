# The operator's console and "Sign in as"

The one place that looks across organisations. Owner's spec: `SPEC-1.28-and-friend-readiness`
(Part B) and Part F in the vault. Code: `internal/orgs/console.go` (handlers, central log and
record), `console_tailnet.go` (the listener, its doors and routes), `console_permissions.go`
(the permission list), `console_staff.go` (staff, groups, the owner), `console_handoff.go` (how a
"Sign in as" reaches a browser tab), `flags.go`, `invitations.go`,
`internal/handler/support.go` (what one organisation answers, and the session itself),
`frontend/src/routes/console`, `frontend/src/lib/console.ts`,
`frontend/src/lib/components/support-banner.svelte`.

**One door.** The console is served only on its own listener, over Tailscale. **There is no
console inside the customer app** (F-customers): every `/v1/console/*` address on the public
listener is a 404 for everyone, the operator's own customer session included; there is no
`bookmeet_operator` cookie, no `operator` hint in `/v1/users/me` and no Console menu item.
`TestConsole_isNotInTheCustomerApp` holds that. Never add a console route to the public
router, and never give a customer session, API key or AI-app token a way to one: no model or
agent reaches the console.

## The console's own door, over Tailscale (F-access)

Code: `internal/orgs/console_tailnet.go`, tests `console_tailnet_test.go`, start-up
`startConsole` in `cmd/calnode/organisations.go`, serving `entrypoint.sh`.

- `BOOKMEET_CONSOLE=tailnet` opens a **second listener on `127.0.0.1` only**
  (`BOOKMEET_CONSOLE_PORT`, 3001 unless set). Unset: no listener, and nothing else changes.
  It needs organisations (`BOOKMEET_ORGANISATIONS=off` or demo mode: no console).
- It serves the console and nothing else: `GET /` (to `/admin/console`), `GET /admin/console`,
  `GET /admin/console/customers/{id}` and `GET /admin/console/staff` (the admin app's page,
  marked as the console),
  `GET /admin/_app/…` and `/admin/favicon.svg` (real built files only, no page fallback), and
  the `/v1/console/*` routes listed under "Routes" below. No sign-in, no other `/v1`, no MCP,
  no booking pages.
- **Who:** each request must carry exactly one `Tailscale-User-Login` header whose value
  (lower-cased, trimmed) is on the staff list ("Staff and permissions" below). Everyone else
  gets a plain 404 for every address, built files included.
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
  test walks them, sends every changing route without those headers, and compares both
  organisations' databases and the central tables. `api.ts` adds the header when
  the page is the console.
- **Headers:** `Cache-Control: no-store`, `X-Frame-Options: DENY`, `frame-ancestors 'none'`,
  `nosniff`, no referrer, same-origin resource and opener policies. The page's policy is
  `default-src 'none'` with only its own files, and its one inline start-up script by hash
  (computed from the built page at start-up). Links to other sites (the web font) are taken
  out of the page there. Styles keep `'unsafe-inline'`: components set style attributes.
- **A new route** goes in `tailnetRoutes` through `mux.route(pattern, handler, permissions…)`
  (which hands the handler who is asking, checks the permissions, and refuses a request that
  did not come through the door), in `tailnetInventory` and in `routeNeeds`
  (`console_staff_test.go`), whose tests fail otherwise. A route added any other way answers
  nobody. A route that changes something also needs its own test of who may and what it
  writes.
- **The operator log records the Tailscale login.** Handlers get it as `operator`, so
  `support_log.operator` and `console_actions.operator` are the login of whoever acted, not
  the configured address. Every
  request let in is logged with the login (`console: request`), every refusal with the
  login it claimed (`console: refused`).
- **The page** is the same built admin app. The server puts
  `<meta name="bookmeet-console">` in the page it serves there; `$lib/console-door.ts` reads
  it and the layout then draws only the console (no navigation, no sign-in, no call to the
  customer app). It is a hint for what to draw. The listener authorises every request.
  **Without the mark the console's pages draw "Page not found" and call no console
  address**: that is what `/admin/console` is in the customer app.
- **On Fly** (`entrypoint.sh`, `TAILSCALE_SERVE`): staging keeps the app on 443 and adds the console on 8443
  (`app+console`). **Production is not switched on yet**: its `fly.toml` gets `TAILSCALE=1`,
  `BOOKMEET_CONSOLE=tailnet`, `TAILSCALE_HOSTNAME=bookmeet-console` and `TAILSCALE_SERVE=console`
  (the console on 443 and nothing else) only once the owner has approved the tailnet side. `tailscale serve reset` runs first on every
  start, because settings made with `--bg` are kept in the state directory. Without
  `TAILSCALE_AUTHKEY` nothing joins. The tailnet's own access rules decide who can reach
  the node at all; the login list is the second lock, not the only one.
- Not checked on a real tailnet by the session that built it: see the pull request.

## The console's door behind Cloudflare Access (production; J, 2026-12-07)
Production does not join the tailnet. `console.bookmeet.date` is public at Cloudflare, and
Cloudflare Access lets only the listed emails through (Jonah's #devops step 2). Code:
`internal/orgs/console_cloudflare.go`.
- `BOOKMEET_CONSOLE=cloudflare` swaps the door's check: exactly one `Cf-Access-Jwt-Assertion`,
  RS256-signed by a current key of the team (`BOOKMEET_CF_ACCESS_TEAM_DOMAIN`, keys from
  `/cdn-cgi/access/certs`, re-read hourly or on an unknown key id, at most every 30 s),
  `aud` holding `BOOKMEET_CF_ACCESS_AUD`, `iss` the team, not expired, not before `nbf`,
  and an `email` on the staff list. Anything else is the same 404. The token is never
  logged and never reaches a handler. Missing team or audience: no console. Cloudflare
  Access itself lets in `@tokamaklabs.app` addresses only (F2 §6), so **everyone on
  production's staff list, the owner included, needs such an address**.
- `BOOKMEET_CONSOLE_HOST` (for example `console.bookmeet.date`) serves the console on the
  public listener for that host alone (`withConsoleHost`), because Cloudflare reaches the
  public app. Every other host (bookmeet.date, bookmeet.fly.dev) is the customer app, which
  has no console; that host without a good stamp is 404 on everything.
- Keys are trusted for an hour at most; when they cannot be read again the door fails
  closed (404 for everyone) until Cloudflare answers. Emails compare without case.
- `deploy.sh production` stops while any of `BOOKMEET_OPERATOR_EMAIL`, `BOOKMEET_CONSOLE`,
  `BOOKMEET_CONSOLE_HOST`, `BOOKMEET_CF_ACCESS_TEAM_DOMAIN`, `BOOKMEET_CF_ACCESS_AUD` is
  missing on production (Fly
  secret names or fly.toml `[env]`). Order: Jonah's Access app and Fly's certificate, then
  the settings, then the release.
- Staging keeps `tailnet`. The page says "Over Cloudflare as …" from `whoami`'s `door`.
- Tests: `console_cloudflare_test.go` (forged key, wrong audience or issuer, expired, no
  header, wrong email, `alg none`, HS256, swapped claims, two tokens, the public listener).

## Staff and permissions (F2)
Who the door names (Tailscale or Cloudflare) is looked up in the central staff list **on
every request**; nothing is remembered between requests. Being the owner of organisation 1
and signed in to the customer app is nothing here.

- **The list of permissions** is `consoleAreas` (`console_permissions.go`): a row per area,
  its actions as checkboxes (`customers.view`, `features.edit`, …). The Staff screen draws
  from it. **A new console area adds its row there**; it is then the owner's and nobody
  else's until ticked.
- **Not on the list: 404. On it without a route's permission: 403 "Not allowed".** Hiding a
  button is not the check. Acting on a customer also needs `customers.view`; a screen's
  actions also need that screen's `view`; one account's feature switch needs both.
- **Answers are narrowed too.** A customer page carries switches only with `features.view`,
  logs only with `supportlog.view`. **Without `contacts.view` no answer carries a customer's
  email address** (fields emptied, addresses typed into names blanked, search does not match
  addresses). A new answer with a customer's address in it goes through `consoleViewer`
  (`address`, `text`, `user`) and into `TestStaff_contactDetailsAreHidden`. "Sign in as"
  opens the person's own account, addresses included: that is its own box.
- **Groups** are named sets of boxes. A person's own ticks and unticks are stored only where
  they differ from the group (what the screen marks); when a group comes to say the same,
  the difference is dropped. **A group that still has members cannot be deleted** (409
  "Move these people to another group first", with `members`; J, 2026-12-08).
- **The owner** is recorded once from `BOOKMEET_OPERATOR_EMAIL` (at start), holds every
  permission including ones added later, and no route can change or remove them. Changing
  the setting later does not move the owner (the server log says they differ); moving it is
  a hand edit of `console_staff` in the central database.
- **Break-glass:** if the staff list cannot be read, or holds no owner (empty included), the
  address in `BOOKMEET_OPERATOR_EMAIL`, as the door's signed identity names it, is let in as
  the owner, and is recorded again where the table allows. Nobody else is. Neither an owner
  on record nor the setting: no console.
- **Giving:** nobody gives a box they do not hold; only the owner gives `staff.*`.
- **Nobody but the owner acts on someone above them** (`notAbove`): no edit or removal of a
  person, and no edit or deletion of a group, that holds a box the actor does not hold. A
  group change that would alter such a member's access is refused too; a rename that alters
  nobody's is not (unless the group itself holds the box).
- **Addresses** are trimmed and lower-cased (`consoleLogin`) when saved, read and looked
  up; `console_staff_email_lower` is unique on `lower(email)`. `migrateStaffEmails` runs
  each time the central database is opened; **two rows for one address stop the start**.
- **If `BOOKMEET_OPERATOR_EMAIL` differs from the owner on record**, the record wins, the
  log warns at start, and `whoami` tells the owner (`owner_setting_differs`), which the
  console shows as a notice.
- **Losing `signinas.use`** (removal, untick, leaving or changing a group) ends that person's
  open "Sign in as" sessions and unused codes (`endSupportNoLongerAllowed`).
- Every change is a row in `console_staff_log` (who, what, before, after, when), written in
  the same transaction as the change, and shown on the Staff screen.
- **Every customer action is recorded too** (`console_actions`, below, and `support_log`).
  No console route edits or removes a line of any of the three.
- **"Sign in as" requires a reason** (`support_log.reason`, up to 300 characters).
- A column added to an existing central table goes in `centralColumns` (`central.go`).
- Not built: limiting a person to certain customers (F2 §7). It would be a new table of
  `(staff_id, org_id)` (`console_staff.id` is never reused) and a second check in
  `Manager.customer` and the lists, beside the permission.
- **Not recorded: what is changed inside a "Sign in as" session.** The log has who, whom,
  why, when it started and ended, not each change made in the customer's account.
- `BOOKMEET_OPERATOR_EMAIL` still marks organisation 1 as the operator's own
  (`SetOperator`, on organisation 1 alone), which is what `OperatorsSettings` guards.

## Routes (the manager's own, not in an organisation's route table)
All on the console's listener, through `mux.route`, in `tailnetInventory` (each route's
permissions: `routeNeeds` in `console_staff_test.go`):

| Route | Does |
|---|---|
| `GET /v1/console/whoami` | The login the door accepted, and what it may do |
| `GET`, `POST /v1/console/staff`, `PUT`, `DELETE /v1/console/staff/{id}` | The staff list, groups and record of changes; add, change, remove a person |
| `POST /v1/console/groups`, `PUT`, `DELETE /v1/console/groups/{id}` | Make, change, delete a group |
| `GET /v1/console/customers?q=` | Every account: name, owner, people count, created, last active, where its mail goes from. **Search is on the server**: `q` matches the account's name or any person's name or email, case-insensitive; `matched` says which people matched. Also the BookMeet sender's status |
| `GET /v1/console/customers/{id}` | One customer: the same facts, each person (name, email, role, what they have connected, their feature switches, whether they sign in with a password), the account's features, its "Sign in as" log and the console's record for it |
| `PUT /v1/console/customers/{id}/people/{user}/flags` | One person's own switch for a feature: `{"flag", "state": "on" \| "off" \| "default"}` |
| `POST /v1/console/customers/{id}/people/{user}/reset` | Sends that person the ordinary password-reset email |
| `POST /v1/console/customers/{id}/people/{user}/support` | "Sign in as": takes `{"reason"}`, starts the session and answers with a one-time address |
| `GET /v1/console/support/log` | The newest "Sign in as" entries, all accounts, and the record of what concerns no one account |
| `GET`, `PUT /v1/console/flags` | Features per account and for all accounts (`feature-flags.md`) |
| `GET /v1/console/beta`, `GET /v1/console/beta.csv` | Beta signups from the homepage, newest first, and the same as CSV (`beta.go`). Needs "Beta signups: view" and "Customer contact details: view"; page `/admin/console/beta` |
| `GET`, `POST /v1/console/invitations`, `POST /v1/console/invitations/withdraw` | Invitations (below) |

On the **public** listener the manager has two routes of its own (`ownRoutes`, inventory
`ownInventory` in `console_test.go`, no entry in `routeRules` because no organisation is
chosen): `GET`/`POST /join/{token}` and `GET /support/enter`.

The console never opens an organisation's database. It asks the organisation's handler
(`Summary`, `SupportMembers`, `SetPersonFlag`, `SendPasswordResetTo`, `StartSupportSession`,
`EndSupportSession`), which answers from its own. A customer's page is built from that
organisation's handler and from central rows with its `org_id`, and nothing else
(`TestConsole_customerPage`).

## What a customer's page shows, and never shows
- Owner, people (name, email, role), created, last active (the newest of: a person's own sign-in,
  never a "Sign in as"; a booking being made), where mail goes from.
- **Connected calendars and apps by kind only** (`connectedKinds`): "Google Calendar",
  "Microsoft calendar", "CalDAV calendar", "Zoom", "Gmail, to send from", "Telegram",
  "An AI app". **Never** the connected account's address, a token, a calendar's name or
  contents, a booking or a guest. A new kind of connection gets a name there, not a field.
- Each person's feature switches, the account's features, the account's "Sign in as" log,
  and the console's record for the account (`console_actions`).

## The console's record (`console_actions`, central)
Who (the door's login), what, for which account and person, how it stood before and after,
when. Written **before** the action (`note`); an action that cannot be recorded does not
happen, and one that then fails has its line amended ("not sent: …", after = before). It
holds a feature switch for a person (`feature`), for an account or all of them
(`account_feature`), a password-reset email (`password_reset`), and an invitation made or
withdrawn (`invitation`, `invitation_withdrawn`). It never holds a token, a link or a
password. "Sign in as" keeps its own log, `support_log`, with the reason given. What is for
no one account (org 0) is listed with the support log.

## A feature for one person
`SetPersonFlag` writes the person's own switch in **their organisation's**
`feature_flag_overrides` (the table organisation 1 already uses per person; no migration).
For an account on the shared service `featureOn` reads that switch first and the account's
flag after it, so the operator can give one person a beta without the whole account.
"Follow account" removes it. The person must be an active member of that organisation; a
kill switch (`forced_off`) is never per person. An "all accounts" change does not remove
people's own switches: the customer page shows each one. The account's own owner still
cannot change any of it (`/v1/feature-flags` answers 403 there).

## A password-reset email
`SendPasswordResetTo` runs the ordinary "Forgot password" flow for that person: the same
token (random, kept as a hash, one hour, single use), the same email, through that
organisation's own mailer, to that person's address alone. The console never sees, sets or
answers with a password, the token or the link. It refuses plainly, sends nothing and says
so when the account cannot send email (no mail settings of its own and no BookMeet sender)
or the person does not sign in with a password. Unlike the public form it reports a mail
server's refusal (502): the operator needs to know the person got nothing.

## "Sign in as"
- It is an ordinary row in **that organisation's** `sessions` table with `support_by` set
  (migration 00097) to the operator's Tailscale login. Every request is then authorised as
  that user by that organisation's handler, against that database alone. It cannot read
  another organisation.
- 60 minutes (`SupportSessionLength`), never renewed.
- **The hand-off** (`console_handoff.go`). The console is another origin and cannot set the
  customer app's cookie. `POST …/support` starts the session, writes the start to
  `support_log` (no log line, no session), and answers with
  `<BASE_URL>/support/enter?code=…`. The console's page opens that in a new tab; the public
  listener sets the session cookie and sends the tab to `/admin/`. The code is 32 random
  bytes, kept only as a SHA-256 in `support_handoffs` (central); it works **once** (the row
  is deleted by the statement that reads it) for **60 seconds**; it opens the one session
  it was made for (the session id is stored only encrypted under a key made from the code,
  and the row names the session's hash); an unknown, used or late code is the plain 404 of
  a missing page; the answer is never cached and sends no referrer; twenty tries a minute
  per address; the code is never written to a log (the request log records the path
  alone, and `supportEnter` logs the organisation only). A code nobody used in its minute
  ends the session it was for and the log says so. **Only `consoleSignInAs` calls
  `newHandoff`.** What it cannot do: tie the code to the operator's own browser. Whoever
  holds the address inside its minute, before the console's page opens it, gets the
  session; the address travels from the console's listener to the console's page over
  Tailscale and nowhere else, and is not put in the central record.
- **Ending it.** The banner's "End support session" signs the support session out
  (`POST /v1/auth/logout`, as the session itself), which deletes it and writes the end to
  the log (`OnSupportEnd`); the tab then shows "Support session ended" and nothing of the
  account. There is no operator session in the customer app to go back to.
- **Only the owner of organisation 1 can change the operator's settings, and no admin there
  can become them.** `OperatorsSettings` keeps the settings that could be used for it (the
  mail server, scripts on public pages, stored keys) to the owner. See `organisations.md`.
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
  user, times, and a hash of the session id (never the id). A session that ran out shows as
  "expired" in the log.
- `GET /v1/users/me` carries `support: {by, organisation}`; the layout shows the banner on
  every page from it.

## What the operator can see
In the console: what "What a customer's page shows" lists. Through "Sign in as": everything
that user can see in the web admin (their settings, bookings, guests' names and emails,
calendar connection status). Not their passwords, not their AI apps or Telegram, and not
another account while signed in to one.

## Features per account (1.30)

The console's home page ("Features for all accounts") and each customer's page switch the
major features for all accounts or for one: `GET` and `PUT /v1/console/flags`, in
`internal/orgs/flags.go`. The rules are in `feature-flags.md`. Organisation 1's flags are
per person, on its own Feature flags page (and, for one person, from its customer page).

## Invitations (1.41)

How someone outside gets an account of their own before sign-up exists: the operator makes an
invitation on the console's home page and passes the link on themself. Code:
`internal/orgs/invitations.go`.
- `GET` and `POST /v1/console/invitations`, `POST /v1/console/invitations/withdraw`: on the
  console's listener, as every console route. `GET` and `POST /join/{token}` are public and
  are the manager's own routes (no organisation is chosen, no entry in `routeRules`).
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
- No model, agent or API key can make an invitation: the console answers only on its own
  listener.

## Words on the console's pages
"Cancel" only ever means cancelling a booking or a link. A dialog backs out with "Back",
"Keep it" or "Close". Every time shown has a label saying what it is.
