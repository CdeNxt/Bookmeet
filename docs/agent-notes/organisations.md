# Organisations: one service, a database per organisation

Code: `internal/orgs` (router, manager, central database, backups), `internal/handler/orgs.go`
(what a handler answers about itself), `cmd/calnode/organisations.go` (start-up, commands).

## Shape
- Each organisation has its own SQLite file with the ordinary schema. **No `tenant_id`
  columns.** Upstream migrations apply to every file unchanged.
- Each organisation gets its own `Handler`, routes, rate limits, clients and background
  workers. Handler code cannot reach another organisation: it only holds its own database.
- **Only `internal/orgs` opens an organisation's database** (`openOrg`) and only its router
  picks the organisation for a request.
- Organisation 1 is the database the install already had, at the same path. Others are in
  `<data>/orgs/<id>/`. The central database is `<data>/central.db`: organisations, public
  names, memberships. It is an index; each organisation's database is the truth.
- With one organisation the router passes everything straight to organisation 1.

## Rules when adding things
- **A new route needs a rule** in `routeRules` (`router.go`). A route behind a session or API
  key is `signedIn`. A public one must name the organisation by something in the request.
  A test fails otherwise.
- **A new MCP tool needs a case** in `toolCases` (`isolation_test.go`).
- The isolation suite is a release gate. Never skip or weaken it.
- Routing is not authorisation: the chosen organisation authenticates the request itself.
- **A new public name** (an address with no token) must be claimed with `nameAvailable`
  before it is saved, and listed in `PublicNameList`.
- **A new credential in a public URL** needs a `Credential` kind in `handler/orgs.go`.
- **A new secret in a URL path** also goes in `tokenPathPrefixes`
  (`internal/server/middleware.go`), or the request log writes it out.
- **A stored secret goes only to the server it was saved for** (review note 17.2). A
  setting that keeps a key or password beside an address the owner can edit must refuse a
  change of server without that server's secret, and a "test" route must not send the
  stored secret to an address from the request: `sameServer` in `llm_settings.go`, and the
  host check in `email_settings.go`. Tests: `secret_reuse_test.go`.
- **Package-level variables in `handler` are shared by all organisations.** Key them by a
  random id and check the owner, or put them on `Handler`.
- A public name never moves to another organisation, even after a rename or deletion.
- **The platform's own keys never go to organisations after the first.** Recording
  storage is the backup bucket, so they have no recording until each gets its own.
- Calendar and Zoom connections finish only in a browser signed in as whoever started them.
- Call `nameAvailable` before opening a transaction (it reads other databases; one
  connection each).

## Install-wide settings, and why
| Setting | Why |
|---|---|
| Platform secret and recovery secret | Wraps each organisation's own data key. `rotate-key` and `recover-key` cover every organisation |
| `BASE_URL`, public URL, proxy settings | One service, one address |
| Google and Microsoft OAuth app | One registered redirect address. Organisation 1's saved Google keys are used if the environment has none; an organisation's saved keys win |
| Mail: the BookMeet sender (`BOOKMEET_SENDER_ADDRESS`, `_NAME`, `_SMTP_HOST/PORT/USER/PASS/TLS/STARTTLS`, `_RESEND_KEY`) | The service's own address. An organisation with no mail settings of its own sends from it; blanking its settings falls back to it at once. Set when it has an address and a way to deliver. **Unset: such an organisation sends nothing** and the console says "BookMeet sender not set". It is never organisation 1's settings or `EMAIL_SMTP_*` (those are organisation 1's own): no organisation sends as another's owner. Never copied into a database. Server configuration: restart to change it |
| Zoom app (`ZOOM_CLIENT_ID`, `ZOOM_CLIENT_SECRET`, `ZOOM_SECRET_TOKEN`) | As Google: one shared app, one registered redirect address, and since 1.48.0 every organisation gets it (the `zoom` flag withholds it per account; off for a new one). Each person connects their own Zoom account; tokens stay in their organisation's database. `ZOOM_SECRET_TOKEN` is the app's Secret Token: it verifies Zoom's removal notice at the public `POST /v1/zoom/deauthorized`, which goes to organisation 1 (`firstOrg`) and removes that Zoom user's connection in every loaded organisation (`SetZoomRemoveEverywhere`). Unset: the address answers 404 |
| `BOOKMEET_GOOGLE_PLACES_KEY` / routes key | Environment, shared; each organisation has its own daily cap |
| Backup replica | See below |
| `BOOKMEET_OPERATOR_EMAIL` | The one service operator: recorded as the console's owner at the first start (once; a later change does not move the owner), and what marks organisation 1 as the operator's own (`operator-console.md`). It opens nothing in the customer app |
| `BOOKMEET_CONSOLE`, `BOOKMEET_CONSOLE_PORT` | The console's own listener (`operator-console.md`). `tailnet` opens it on `127.0.0.1:<port>` (3001), for `tailscale serve` alone; unset means none. Who may use it: the central staff list, matched against the `Tailscale-User-Login` header, which only that listener reads. Its routes are the manager's own and are not in `routeRules`: their inventory is `tailnetInventory` (`console_tailnet_test.go`) |
| `console_staff`, `console_staff_overrides`, `console_groups`, `console_group_permissions`, `console_staff_log` (central tables) | The console's staff, groups and the record of changes to them (`console_staff.go`). Install-wide: they are about the service's own staff, not a customer's users. Only the console writes them |
| `BOOKMEET_CONSOLE=cloudflare`, `BOOKMEET_CONSOLE_HOST`, `BOOKMEET_CF_ACCESS_TEAM_DOMAIN`, `BOOKMEET_CF_ACCESS_AUD` | Production's console door (`operator-console.md`): the same routes, checked against Cloudflare Access's signed token instead of the Tailscale header, and served on the public listener for `BOOKMEET_CONSOLE_HOST` alone. Install-wide, one per service |
| `TAILSCALE_AUTHKEY` (secret), `TAILSCALE_HOSTNAME`, `TAILSCALE_SERVE` | `entrypoint.sh` only, in an image built with `TAILSCALE=1`. `TAILSCALE_SERVE` is what the tailnet sees: `app` (default), `console` (production: the console's listener on 443 and nothing else) or `app+console` (staging: app on 443, console on 8443) |
| Hosted accounts (`handler.SetHosted`, `internal/handler/hosted.go`) | Every organisation but the first. `PlatformOnly` refuses it the platform's settings (email, Google, Zoom, video, storage, payments, AI key), API keys, webhooks and invitations; the admin hides them from `hosted_account` in `/v1/users/me`. **A new route for a platform setting, or a new Developer or Team feature, gets `PlatformOnly`** and a line in `platformRoutes` (`internal/orgs/hosted_test.go`). The isolation world lifts it for organisation 2 so those routes stay covered. |
| The operator's settings (`handler.OperatorsSettings`, `internal/handler/support.go`) | Organisation 1, where the operator is set. Changing where mail is sent from, scripts and tags on public pages, and every stored platform key (AI, Google, Zoom, video, storage, payments) is the **owner's** alone there, not any admin's: an admin could otherwise receive the operator's sign-in link or run a script in the operator's session and reach the console (review note 17.1). **A new route that writes a platform setting, or anything an admin could use to act as the owner, gets `OperatorsSettings`** and a line in `operatorsSettings` (`internal/orgs/operator_settings_test.go`). |
| `account_invitations` (central table) | The operator's invitations to create an account (`operator-console.md`). Only the console writes it; only a link's hash is kept |
| `beta_signups` (central table) and `POST /beta` (public address) | People with no account asking to join the beta, from the homepage's form (`beta.go`). The manager's own route, as `/join/{token}`: no organisation is chosen, so no `routeRules` entry; listed in `ownInventory`. Only the form writes it; only the console reads it. With `BOOKMEET_ORGANISATIONS=off` there is no central database and the form says it could not save |
| `account_flags` (central table) | Which major features each organisation has; "all accounts" is `org_id` 0. Only the console writes it (`feature-flags.md`) |
| `GET /support/enter?code=…` (public address) and `support_handoffs` (central table) | How a "Sign in as" started in the console opens in a tab of the customer app (`operator-console.md`, `console_handoff.go`). The manager's own route, as `/join/{token}`: no organisation is chosen, so no `routeRules` entry; its inventory is `ownInventory` (`console_test.go`). Only a code's hash is kept, for 60 seconds, single use. Only the console's listener makes one |
| `console_actions` (central table) | The console's record: who (Tailscale login) switched a feature or sent a password-reset email, for which account and person. No token, link or password. Only the console writes it |
| A person's own feature switch in an account on the shared service | Kept in that organisation's own `feature_flag_overrides`; only the console writes it (`SetPersonFlag`), and `featureOn` reads it before the account's flag (`feature-flags.md`) |

Not shared: AI model key, Stripe, Telegram bot, LiveKit, storage. Each organisation sets its
own or goes without. (A shared Telegram bot and web push key come later in the plan.)

## Only organisation 1 may add scripts to public pages
All organisations share one web origin. Custom head code and Google tags on one
organisation's page could act as a visitor who is signed in to another. Refused and never
rendered for organisations after the first. Lifting this needs a separate origin per
organisation.

## Commands
```
calnode org list
echo "$PASSWORD" | calnode org create --owner "Ada" --email ada@example.com --name "Studio"
```
A running server loads a new organisation within seconds. Organisation numbers are never
reused. `BOOKMEET_ORGANISATIONS=off` serves organisation 1 alone.

## Memory (measured 2026-12-02, Linux arm64, 1 CPU, container limit 210 MB and 165 MB)
50 organisations: peak 156-162 MB, about 140 MB settled, 9 s to load, about 2.5 MB and 21
goroutines each. This is the program alone: staging's other processes use about 40 MB of its
210 MB, and the second Litestream is not included. Unlocking a data key takes 64 MB, so all
keys are unlocked before any organisation is built, and the memory is freed after each; the
first version without that ran out of memory. No cache limit is set. Measure again with
`BOOKMEET_MEASURE=1` (`TestMemoryOfFiftyOrganisations`) before passing 50 on a small machine.
Start-up waits for every organisation to load, organisation 1 included.

## Backups
Organisation 1: unchanged (`entrypoint.sh`, `/etc/litestream.yml`). Central and the others:
a second Litestream run by the program (`backup.go`), replicas at
`<LITESTREAM_REPLICA_URL>/central.db` and `/orgs/<id>/calnode.db`. Missing files are restored
at start-up; a failed central restore serves organisation 1 only, so an empty file is never
backed up over a real one. A ready organisation whose file is missing is not served.
Uploads are not in Litestream (volume snapshots only), as before.
Restore one organisation by hand: stop the service, move its folder aside, start.

## Rolling back to a release without organisations
Organisation 1 never moved and its schema did not change, so deploy the previous image
(`docs/DEVELOPING.md`, scenario F). The old program ignores `central.db` and `orgs/`.
Organisations after the first are unavailable until the new release is back; their files
stay. Without a deploy: set `BOOKMEET_ORGANISATIONS=off`.

## Must be settled before anyone outside the company gets an organisation (M2)
- An invitation **to join an organisation** can be accepted without proving the email
  address, and that membership then counts for sign-in by email. Verify addresses first.
  (Hosted accounts cannot invite members yet. An invitation to create an account is a
  different thing: its address is fixed by the operator, `operator-console.md`.)
- A sign-in link signs in whichever browser opens it, replacing another organisation's
  session. Ask for confirmation, and name the organisation in the email.
- Organisations without mail settings send from the BookMeet sender, with names they
  chose in the text: needs verification and quotas.
- SMTP, AI, CalDAV and LiveKit addresses may point into the private network. Use the
  strict resolver for organisations after the first.
- Nothing limits how many public names one organisation takes.

## Known limits
- Google and Microsoft **sign-in** reaches organisation 1, or the one already signed in to.
  Others sign in by email until sign-up (M2).
- Finding the owner of a token asks each organisation in turn. Fine for hundreds; index it
  centrally before thousands.
- Google keys and workers are read at load; changes to organisation 1's reach others
  after a restart. The BookMeet sender is server configuration: restart to change it.
- `calnode mcp` (stdio) and `reset-admin` act on organisation 1.
