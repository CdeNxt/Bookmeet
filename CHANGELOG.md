# Changelog

All notable changes to Calnode are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/), and versions follow
[Semantic Versioning](https://semver.org/).

**Pre-1.0 note:** while Calnode is in the `0.x` series, a **minor** bump (e.g.
`0.1` → `0.2`) may include breaking changes to the API, schema, or config. Pin an
exact tag (`ghcr.io/calnode/calnode:0.1.0`) if you need stability between upgrades.
`1.0.0` will mark the point at which the API and schema are declared stable.

## [Unreleased]

## [Bookmeet 1.66.0] - 2026-12-10

### Added
- **A personal welcome, with a preview.** Settings → Booking page: pick Booking, Manage or
  Directory and edit its welcome text beside a phone-sized preview of the real page, drawn
  by the server with the unsaved text in a sandboxed frame. Focusing a field outlines its
  spot; tapping a spot jumps to its field; a blank field is hidden. Nothing is saved until
  Save. The preview follows the plan rules, as the public page does.

## [Bookmeet 1.65.0] - 2026-12-10

### Changed
- **"Powered by BookMeet" in two sizes.** On guest pages, the embed and guest emails, a Free
  account shows a bigger line with the BookMeet mark; Pro a very small line with no mark.
  Neither can be turned off.
- **Your own looks are Pro.** On Free, guests see BookMeet's own look: no own logo or
  banner, BookMeet's email header, auto theme, default glass and effects. The server
  refuses changing them (403); the Booking page marks them Pro with Upgrade. Business name,
  legal links, language, time grouping and page wording stay on Free. What was set before is
  kept and returns on upgrade.

## [Bookmeet 1.64.0] - 2026-12-10

### Changed
- **Settings regrouped.** One list of sections (`frontend/src/lib/settings-sections.json`) feeds
  the laptop's side column, the phone's list and a server test. Your account: Plan, Profile,
  Notifications. Calendars and apps: Calendars (was `/calendar`), Connected apps (was
  `/connections`, now also Zoom, Telegram and Send from my Gmail, each where it can be used).
  Booking page (was Branding), Assistant, Tracking. Platform (operator only): Email, Google
  OAuth, Zoom app, Storage, Payments, AI model, Feature flags. Each phone row shows its current
  value. Old addresses forward with their query, so sign-in returns still land. Calendar and
  Connected apps stay in the sidebar, pointing to the new addresses.
- **Settings → Assistant.** The assistant's on switch and the exceptions switch move off the AI
  page. A hosted account has no on switch (BookMeet's flag is its switch): its admin gets the
  exceptions switch, and the row only while their assistant is active. Messages that named
  "Settings → AI" for the exceptions switch now name "Settings → Assistant", and only to
  someone whose menu has it.

### Fixed
- A hosted admin could set or remove a Telegram bot key, or flip the assistant's on switch,
  through `PATCH /v1/settings/assistant`. Both are now refused (403); the exceptions switch
  stays theirs.
- The business name placeholder no longer says "Orchestratr".

## [Bookmeet 1.63.0] - 2026-12-10

### Added
- **Paying for Pro, in Stripe test mode.** Settings → Plan (hosted accounts, admins) shows the
  plan and what the account uses, with Upgrade at $12 a month or $120 a year through Stripe
  Checkout, and Manage billing through Stripe's portal. The calendar limit sentence gains an
  Upgrade button. Back from Checkout, the server asks Stripe about the session, so Pro is
  immediate; signed webhooks at `/v1/billing/stripe/webhook` keep it current after that.
  Pro while the subscription is active, trialing or past due; Free otherwise. Cancelling
  keeps Pro to the end of the paid period. The console's choice beats Stripe's. Only
  BookMeet's prices and accounts are acted on, and each event once. A live key is refused.
  Off until `BOOKMEET_BILLING_STRIPE_SECRET_KEY` and both price variables are set.

## [Bookmeet 1.62.0] - 2026-12-10

### Changed
- **Settings on a phone is a list.** `/settings` shows every section the person can use, each
  with one line about it and one tap away. Each section is its own page with a "Settings" link
  back, and the phone's Back returns to the list. The dropdown is gone. On a laptop nothing
  changes: the side column stays and `/settings` still opens Profile. Every old settings
  address still opens the same page.

## [Bookmeet 1.61.0] - 2026-12-10

### Changed
- **At most one Telegram message per personal link.** "A link has no times left" is on by
  default; "A link ran out without a booking" is off by default and is never sent after "no
  times left" for the same link. Each has a switch in Settings → Notifications, and each
  message ends by saying so. A message never names a settings page the person cannot open.
- **Settings → Notifications is split into "To you" and "To your guests"**, each naming its
  channel. The link switches appear only when Telegram is linked; otherwise the page offers
  to connect it, or says it is not available yet. The seven booking email switches are
  unchanged.
- The Personal links page names only the ways this person really has to make a link.

## [Bookmeet 1.60.0] - 2026-12-10

### Changed
- **"Powered by BookMeet" on every guest page and email, Free and Pro.** Booking, personal
  link, confirmation, manage and directory pages, the embed widget, and booking emails (HTML
  and plain text). The "Hide Bookmeet branding" setting is gone and a stored value is
  ignored, so every existing page gains the link the day this ships. The link is the plain
  address https://bookmeet.date; the words translate, the name does not.
- **An account's own logo shows to guests on Pro only**, on pages and in emails. On Free it
  is kept and still shown in Settings, and returns on upgrade.
- **Pages under a secret address (`/i/`, `/manage/`, `/approve/`) send no Referer**
  (`Referrer-Policy: no-referrer`).
- The embed widget's footer meets 4.5:1 contrast.

## [Bookmeet 1.59.0] - 2026-12-10

### Added
- **Plans and their limits.** Each hosted account is Free (10 active personal links, 1
  calendar account) or Pro (no limit). The link limit is checked inside the link store, so
  the web app, the API, Claude and ChatGPT, Telegram and Links chat all meet it; the calendar
  limit is checked where every provider saves a connection. A refusal is one plain sentence,
  and an AI app is told that sentence and nothing else. Nothing is ever removed: an account
  over its limit keeps everything and is only refused new ones. Every account that existed
  when plans began is Pro, recorded in the console's log. The operator's own account is
  always Pro.
- **Console: Plan and limits** on each account, behind its own staff permission ("Plans and
  limits": view, edit): the plan, the account's use of it, one-off limits and a note. Every
  change is recorded with what it was before.
- The calendar page says when the plan has no room for another calendar account.

## [Bookmeet 1.58.0] - 2026-12-08

### Added
- **A public homepage at `/`, and `/privacy` and `/terms`**, for Google's and Zoom's reviews.
  Written in full on the server: no script, no cookie, nothing loaded from another site.
  Light and dark follow the device. `/privacy/` and `/terms/` redirect to the address without
  the slash. The legal wording is in `internal/handler/legal/`, word for word as drafted; the
  date line reads "(date set at release)" until `legalUpdated` is set. Google Contacts is not
  named on either page (J, 2026-12-08): it is not built, so the pages ask for no such permission.
- **Small Privacy and Terms links under the sign-in form.**

### Changed
- **`/` no longer redirects to the admin.** The admin is at `/admin/`, which the new pages'
  "Log in" links to. Sign-in, invitations and calendar and Zoom returns already went there.

## [Bookmeet 1.57.0] - 2026-12-08

### Added
- **Console staff and permissions** (J, 2026-12-08, Part F2). The console has its own staff
  list, kept centrally. Each person's access is a set of checkboxes from one list in the code
  (customers, contact details, feature switches, password resets, "Sign in as", support log,
  invitations, staff and groups). Groups are saved sets of boxes that change every member; a
  person can differ box by box, and the screen marks where. The owner is recorded from
  `BOOKMEET_OPERATOR_EMAIL` at the first start, holds everything and cannot be changed in the
  console. Nobody can give a box they lack, and only the owner gives "Staff and groups".
  A group that still has members cannot be deleted. Nobody but the owner can change or
  remove a person or group that holds a permission they lack. Staff addresses are one row
  each in any capitals. The owner is told in the console if `BOOKMEET_OPERATOR_EMAIL` comes
  to name someone else.
  Checked on the server on every request: not on the list is 404, without the permission
  "Not allowed". Every change is logged with before and after, on the new Staff screen.
- Without "Customer contact details: view", no console page or answer carries a customer's
  email address, and search does not match on addresses.
- Taking "Sign in as" away from someone, or removing them, ends the sessions they have open.
- **Break-glass:** if the staff list is ever broken or empty, the owner named in
  `BOOKMEET_OPERATOR_EMAIL` still gets in.
- **"Sign in as" asks for a reason**, which is kept in the log. Customer actions are recorded
  with how things stood before and after; invitations made and withdrawn are now recorded.

### Changed
- **`BOOKMEET_CONSOLE_LOGINS` is no longer read.** Add people on the console's Staff screen.
- The production release script also waits for `BOOKMEET_OPERATOR_EMAIL`.

## [Bookmeet 1.56.0] - 2026-12-07

### Changed
- **Production's console sits behind Cloudflare Access** (J, 2026-12-07): `BOOKMEET_CONSOLE=cloudflare` checks Cloudflare's signed token on every request and serves the console on `BOOKMEET_CONSOLE_HOST` alone. Staging keeps Tailscale.
- **The operator console is its own product, on its own door** (J, 2026-12-05, Part F,
  F-customers). On the console's listener (127.0.0.1 behind `tailscale serve`): every account
  with search by account name, person's name or email; one page per customer with owner,
  people, created, last active, connected calendars and apps by kind only, feature switches
  and that customer's "Sign in as" log. Actions: switch a feature for one person or the
  account, send the ordinary password-reset email (never a password or link shown), make and
  withdraw invitations, and "Sign in as". Each change is recorded with the operator's
  Tailscale login.
- **"Sign in as" hands over by a one-time address.** The console starts and logs the session,
  then opens `GET /support/enter?code=…` on the customer app in a new tab: 32 random bytes,
  only a hash stored, 60 seconds, single use, 404 for anything else, never logged.
- **The console inside the customer app is removed.** Every `/v1/console/*` address on the
  public listener is 404 for everyone, the Console menu item and the `bookmeet_operator`
  cookie are gone. **Do not release this to a server that has no console door**: without
  `BOOKMEET_CONSOLE=tailnet` and Tailscale there is then no console at all.
- For accounts on the shared service a person's own feature switch, set from the console,
  now comes before the account's.

## [Bookmeet 1.55.5] - 2026-12-07

### Changed
- **The card's address comes from the card itself** (Maya's note on 1.55.3): a short hash of
  the card, not the version. A changed card always gets a new address, so ChatGPT fetches it;
  a release that leaves the card alone keeps the address. Every earlier address still answers.
- **BookMeet says it is a modified fork of Calnode** (README, MODIFICATIONS.md, and a notice in
  each file changed from Calnode; Apache-2.0 section 4(b)). Nothing a user sees changes.

## [Bookmeet 1.55.4] - 2026-12-07

### Changed
- **What can be tapped on the card looks it** (Jason's Alex test). Buttons are outlined in
  BookMeet's colour; the rows that only show days and times stay flat grey. A place or a
  meeting type to choose has a round marker, filled when it is the one picked.
- **The card's buttons fit a phone**: Meeting type, Days and times and Place on one row,
  Create link on its own, and "Show my calendar", "Limit to available hours" and a grey
  Discard as plain links underneath.
- **"Times are Pacific time"**, not "America/Los_Angeles": the zone as people say it, or its
  city where it has no everyday name.
- **The line under the card names the next tap and stays true after it**: "Pick a place on
  the card, then tap Create link", or "Check the card and tap Create link".

## [Bookmeet 1.55.3] - 2026-12-07

### Changed
- **A new card address with each version** (`ui://bookmeet/card-<version>.html`), so ChatGPT
  cannot go on showing the card it fetched before a release. Earlier addresses still answer,
  with today's card.
- **ChatGPT is told the card is the whole answer** (`openai/widgetDescription`). This can
  reduce its own copy of the card, not prevent it.

## [Bookmeet 1.55.2] - 2026-12-07

### Fixed
- **A change keeps the link's place** (Maya's rerun of 1.55.1 in Claude). Changing an
  in-person link no longer asks "Which place?" again, and an agent's change that says
  nothing about the place no longer drops it. Only the card's "no place" tap, or an agent's
  `remove_place`, takes it off.

## [Bookmeet 1.55.1] - 2026-12-07

What the first run in the real Claude and ChatGPT apps found (Maya's list and J's own run,
2026-12-07).

### Fixed
- **No more blank cards.** Claude and ChatGPT did not tell BookMeet's card which tool ran, so
  the made link, the links list and the cancelled link came out as "Your assistant has the
  details". Every result now names its tool in `_meta["bookmeet/tool"]`, and the card also
  recognises each result by what it holds. A browser test runs the card with no tool named.
- **The draft card shows what was asked.** The offer now carries the guest, meeting type,
  topic and place query back, and the card starts from those, since an app may never pass it
  the call's arguments (the card showed an empty name and "30 min" for a one-hour request).
- **A first name is enough.** No tool asks for a full name. With no name at all, a card app
  gets the offer with its name box; a change keeps the link's guest.
- **A day that offers nothing is never dropped quietly.** Making or changing a link with such
  a day returns the card with the reason, and the owner's tap goes ahead; an agent passes
  `accept_empty_windows` only after asking. Both apps had dropped a busy Thursday.

### Added
- `duration_minutes` on the link tools: "a one-hour link" picks the owner's one-hour type.
  No type of that length is a refusal naming the lengths they have.

### Changed
- The guide: a four-line answer to "What can BookMeet do?", one line after a card, ask once
  before cancelling, `show_calendar` for "my Thursday" rather than another calendar
  connector, places picked on the card rather than in the chat.
- The recorded-call tools (`get_meeting_notes`, `get_transcript`) are offered only while
  BookMeet's own video is, which it is not (E1).

## [Bookmeet 1.55.0] - 2026-12-06

1.54.0 is held for PR 57 (the console's customer pages, a draft).

### Added
- **Claude and ChatGPT are told what BookMeet can do** (J, 2026-12-05, Part G1). A short
  guide, one file (`internal/handler/assets/mcp-guide.md`), goes first in the MCP
  `instructions`: what the owner may ask and the tool for each, that a place is set on the
  link with `place` and never by a new meeting type, never to say BookMeet can't make links,
  and to reply in a line or two. The new read-only tool `bookmeet_help` returns the same, for
  apps that ignore `instructions`. A test fails when a tool and the guide drift apart.

### Changed
- **Every tool has a plain title and first sentence** (G2), such as "Make a booking link for one
  guest", and every hint set explicitly: `readOnlyHint` on reads, `destructiveHint` only on
  the two cancel tools.
- **The card shows only words written for the owner** (G4). The model's next-step advice no
  longer appears in a red box; a link that waits for its place shows the places as buttons,
  also when the assistant asked to create it straight away. Refusals carry a sentence for the
  owner in `_meta`; the card never draws a tool's text. Fixed the same leak on the booked card
  and the calendar card's day lines.

## [Bookmeet 1.53.0] - 2026-12-05

### Changed
- **The Bookings page works like the Personal links page** (J, 2026-12-05, F6, F1, F2). You see
  the bookings you host and nobody else's, an admin and the owner included (web, API and
  MCP). Three chips, Upcoming, Past and Cancelled, replace the tabs and the status list; more
  than one can be on, and the choice is saved per person (migration 00101, `PUT
  /v1/bookings/view`). Search covers guest name, email and meeting name; a short date picker
  offers This week, Next 7 days, Last 30 days or picked dates. Each row names the guest, the
  meeting and the time in words, with "Move" and "Cancel" as words.
- **"Cancel" only ever cancels a booking or a link.** The shared confirm box backs out with
  "Keep it"; panels close with an X named "Close" or "Keep it as is".
- An admin archiving a member can still cancel that member's upcoming meetings, through
  `POST /v1/users/{id}/upcoming-bookings/{bookingId}/cancel` (admin only).

## [Bookmeet 1.52.0] - 2026-12-05

### Added
- **The operator console's own door, staging only for now** (J, 2026-12-05, Part F, F-access).
  With `BOOKMEET_CONSOLE=tailnet` the server opens a second listener on `127.0.0.1` that
  serves the console and nothing else, for `tailscale serve` on the same machine. It answers
  only when Tailscale's `Tailscale-User-Login` header names the operator
  (`BOOKMEET_OPERATOR_EMAIL`) or a login in `BOOKMEET_CONSOLE_LOGINS`; everyone else gets 404
  on every path. No cookie, API key or AI-app token is read there, and the public listener
  never reads the header. Read-only in this step: accounts and the "Sign in as" log. The
  console inside the app is unchanged. Production's packaging is not changed yet.

## [Bookmeet 1.51.0] - 2026-12-05

### Added
- **BookMeet's logo in the browser tab and on the home screen** (J, 2026-12-05, F9). The admin
  has a real `.ico`, PNG tab icons, a 180 px iPhone home-screen icon and an app manifest with
  192 and 512 icons (plain and maskable), so "Add to Home Screen" and "Install app" save the
  logo under the name BookMeet. Public booking pages carry the tab icons too. `/favicon.ico`
  now answers with a real `.ico` instead of the SVG.

## [Bookmeet 1.50.0] - 2026-12-05

From J's phone testing (spec items F3, F4, F5, F7, F8).

### Changed
- **Event types are their owner's alone (F4).** Nobody lists, opens or changes another
  person's event type: not an admin, not the account's owner, on the page, the API or the
  AI-app tools (`list_event_types`, `get_event_type`). "All event types" is gone and
  `?scope=all` is ignored. Upstream let any admin manage every type. When shared types
  exist they will show under "Shared with me".
- **"On booking page" is a switch on the Event Types list (F3)**, beside Active, saved
  right there. The "Not listed" pill is gone.
- **Personal link cards read in two seconds (F8).** One status pill per card (Not opened
  yet, Opened, Booked, Expired, Cancelled); every time has a label word ("Meeting:", "Can
  book:", "Booked", "Opened"); a booked card folds the offered slots under "Times offered";
  "time slots", never "windows"; actions in words (Move, Cancel, Copy link, Cancel link).
  `GET /v1/personal-links` adds `duration_minutes` and `booked_outside_hours`.
- **Calendar page on a phone (F7).** One stacked card per account: the full address,
  "Add bookings here" as a clear choice, "Manage calendars" as a full-width button that
  opens the list, Disconnect at the bottom.
- **"Cancel" only ever cancels a booking or a link.** Closing or backing out now reads
  "Close", "Keep it as is" or "Keep it connected" on these pages, and the reschedule panel
  closes with an X.

### Added
- **Copy a day's hours in two taps (F5).** On Availability each day with hours has a copy
  button: "Copy to weekdays", "Copy to every day", or tick days and Apply. A notice offers
  Undo for a few seconds.

## [Bookmeet 1.49.2] - 2026-12-05

### Security
- **A "Sign in as" session cannot connect or disconnect a person's Zoom (review note 27).**
  `GET /v1/zoom/connect` and `DELETE /v1/zoom` now refuse a support session, as the AI-app
  and Telegram routes already do. The Zoom callback already refused one. This went out
  unfixed in 1.48.0; Zoom had no keys on any server in between.

### Changed
- Plainer words where Zoom is connected: "Bookings with a Zoom location get a Zoom link from
  your account."

## [Bookmeet 1.49.1] - 2026-12-05

### Security
- **No tracking on a page whose address is a secret (review note 17.3).** A personal link
  (`/i/{token}`) and a booking's manage page (`/manage/{token}`) no longer load Google
  Analytics, Google Tag Manager or the custom head HTML, whatever the tracking settings say.
  Those tags send the page's address with every hit, which would hand the link or the
  cancel-and-reschedule key to a third party. Public booking pages are unchanged.
- **A guest's typed name stays out of the assistant's history (review note 17.5).** When a
  guest books through a personal link, the line left for the Telegram assistant names them
  as the owner did, never as they typed. The owner's Telegram note shows the typed name
  beside it only when it differs, on one line and cut to 80 characters.

## [Bookmeet 1.49.0] - 2026-12-05

### Added
- **Filter chips on Personal links (part D4).** Open, Booked, Past and All above the list,
  one tap each, more than one at a time. Past is cancelled, ran out and replaced. A new
  person sees Open and Booked, so past links are out of the way.
- **The view is saved for the person**, on the server (`users.personal_links_view`,
  migration 00100; `PUT /v1/personal-links/view`), so phone and laptop show the same list.
  It is their own: nobody else's choice changes it, and a "Sign in as" session can't.
- **Search works with the chips.** It looks in the chosen groups, by guest name, email,
  meeting type and topic, and when nothing matches there it says so with one tap on
  "Search all".

### Changed
- A booked link's actions are words, **Move** and **Cancel**, not bare icons. Move opens
  the same reschedule panel as before.

## [Bookmeet 1.48.0] - 2026-12-05

### Added
- **Zoom for hosted accounts, behind a flag (part E3).** BookMeet's own Zoom app is now
  shared by every account, as its Google app is. A person connects their own Zoom account
  on the Calendar page and can then pick Zoom as a meeting type's location. The new `zoom`
  flag decides who sees it: off for a new account and for members, on for the owner of the
  first account; the operator switches it per account. With the flag off there is no Zoom
  on the Calendar page and Zoom reads "Not available yet" in the location list.
- **Zoom's removal notice** (`POST /v1/zoom/deauthorized`, needs `ZOOM_SECRET_TOKEN`). When
  a person removes the app on Zoom's side, BookMeet checks Zoom's signature and deletes
  their Zoom connection in every account. Meeting types and bookings stay. Without the
  secret the address answers 404.

### Changed
- Disconnecting Zoom now also revokes the token at Zoom.
- Connecting keeps Zoom's id for the person (`zoom_connections.zoom_user_id`, migration
  00099, added with an empty default; existing connections keep working).
- Bookings are not flagged: a meeting type already on Zoom keeps getting its meetings.

## [Bookmeet 1.47.0] - 2026-12-05

### Changed
- **The location list shows what works (part E4).** On a meeting type, Google Meet, Zoom
  and Microsoft Teams are greyed when BookMeet can't make their link for this person yet,
  each with the next step beside it: "Connect Google Calendar", "Connect Zoom", "Connect
  Microsoft", or "Not available yet" where there is nothing to connect. A greyed choice
  can't be picked. A line under the list points to the Calendar page.
- **Google Meet is first in the list.** A new meeting type already starts on Google Meet
  when a Google Calendar is connected; a test now holds that it wins over Zoom.
- The list and what works come from the server (`location_options` on a meeting type), for
  the meeting type's owner, so the page and the save check can't disagree. A meeting type
  saved with a pasted Zoom, Meet or Teams link keeps it and can still be saved. A pasted
  link for a new one goes under "Video link".

## [Bookmeet 1.46.0] - 2026-12-05

### Changed
- **Google Meet links, added automatically (part E2).** A meeting type set to Google Meet
  gets its link from the host's Google Calendar on every booking: it is on the calendar
  event, in the guest's confirmation and in the invite. It stays the same when the meeting
  is moved and goes when it is cancelled. This was already in Calnode; this release proves
  it with tests and changes the words. It uses the calendar permission already given.
- Without a Google Calendar connected, choosing Google Meet now says **"Connect Google
  Calendar to add Meet links"**, with a link to the Calendar page, on the page and in the
  error when saving. A link you paste still works. Simpler: one sentence that names the next
  step, where there were two about what could not be done.

### Fixed
- **A meeting type could not be switched to Google Meet from the page** when it already had
  a phone number or a link: the old value stayed in the field, and even when emptied it was
  kept, so saving failed with "enter a valid Google Meet link". Choosing a different kind of
  location now empties the field (going back brings the saved value back), and an empty
  field is saved as empty.

## [Bookmeet 1.45.0] - 2026-12-05

### Changed
- **BookMeet's own video rooms are no longer offered** (owner's decision, part E1). "BookMeet
  video" is gone from the list of locations on a meeting type, and "Video" is gone from
  Settings. Meeting links come from Google Meet, Zoom, Microsoft Teams or a link you paste.
  Simpler: one fewer choice to weigh on every meeting type, and one fewer service to set up.
- Nothing was removed and nothing existing breaks. A meeting that already has a room keeps
  it. A meeting type that still has the video room as its location says it is no longer
  offered and asks for another; it can still be edited. The server refuses to give the
  video room to any meeting type, a copy of such a type becomes "in person" for you to
  change, and a video server can be disconnected but not set or changed.
- At start-up the log says how many meeting types and upcoming meetings still use the
  video room.

## [Bookmeet 1.44.2] - 2026-12-05

### Security
- **What a "Sign in as" support session cannot do, completed** (review note 17.6):
  - It can no longer copy a personal link's address. The address works for whoever holds
    it, long after the support hour is over.
  - It can no longer disconnect the person's AI apps or unlink their Telegram.
  - When the person's sessions are ended by a password change, an admin setting their
    password, or a password reset, a support session open at that moment is recorded in
    the log as ended then, not shown an hour later as "expired".

## [Bookmeet 1.44.1] - 2026-12-05

### Security
- **A saved key or password is only ever sent to the server it was saved for** (review note
  17.2). Before, changing the AI endpoint or the mail server's host kept the saved API key
  or SMTP password and sent it to the new address, and "Test connection" sent the saved AI
  key to whatever address was typed in the box. Now:
  - Changing the AI endpoint to a different server needs that server's API key in the same
    save; without it the save is refused and says which server the saved key is for.
  - "Test connection" uses the saved key only when the address is the server it was saved
    for. Any other address is tested with the key you type, or with none.
  - Changing the SMTP host needs that host's password in the same save.
  Changing the model, a path on the same server, or anything else is as before.

## [Bookmeet 1.44.0] - 2026-12-05

### Changed
- **A booked link shows its meeting as a coloured pill** beside the guest's name and the
  meeting type: "Kendall Cohan · 30 Min Meeting  [Thu 10 Dec, 11:00 – 11:30 AM]". The times
  the link offered and "booked on" are on the smaller line beneath. Simpler: the one thing
  you look for on a booked link is now the first thing on its row, and that row is one
  line shorter.
- **Dates on Personal links are written in words:** "Tue 9 Dec", never 09/12/2026, which
  reads as 12 September to some and 9 December to others. The year appears only when it is
  not this year; the clock follows your 12 or 24 hour setting. New screens use the same.
- **"Outside your usual hours" is shown only when it is true**, as a small amber tag. It
  used to appear on every link that was allowed to offer such times, whether or not it did.
  Now each window is checked against your hours as they are today, and a link whose windows
  are all inside them has no tag.
- **Personal links read properly on a phone.** Each row stacks on a narrow screen: the
  guest's full name, the meeting type and length, the booked meeting and the times offered
  each get their own line and wrap, with the status and buttons on a line beneath. Nothing
  is cut off any more ("30 Mi…", "04:0…").
- A link with several windows says so. Before a booking: "2 windows:" and then the times.
  After one: the window that was booked and "1 of 2 windows", not only the first window.

## [Bookmeet 1.43.1] - 2026-12-05

### Security
- **In the chat on Personal links, only your tap makes, changes or cancels a link.** Before,
  when what you asked for was inside your own rules, the assistant's own call made or
  cancelled the link at once. That assistant also reads what guests typed (a name, an email
  address), so a guest's text could in principle have talked it into cancelling your
  links. Now its call only shows the card: the offer with its button, or the link with
  Cancel link. Your tap on the card does it. Your own AI app (Claude, ChatGPT) is
  unchanged. (Review note 17.4.)
- A test now pins what the public booking lookup returns, so it can never start showing a
  guest's name or email by accident. (Review note 17.9: checked, nothing to fix.)

### Fixed
- The card's **Cancel link** button did nothing but show an error in the chat on Personal
  links: the chat refused that one call. It works now.

## [Bookmeet 1.43.0] - 2026-12-05

### Added
- **A booked personal link shows its booking, and you can move or cancel it right there.**
  On the Personal links page a booked link now says who booked, when they booked it and
  when the meeting is. Its row has the same Reschedule and Cancel as the Bookings page:
  the same times offered, the same question before cancelling, the same emails to your
  guest. They are the Bookings page's own panel and dialog, not a second version.
- After you cancel, the link is open again at once (one booking at a time per link), so
  your guest can pick another time until the link runs out. Your AI app's list of links
  says the same.

### Changed
- The Reschedule and Cancel buttons on the Bookings page now have names a screen reader
  can read.

## [Bookmeet 1.42.1] - 2026-12-05

### Security
- **In BookMeet's own account, the install's settings are the owner's alone.** An admin
  who is not the owner can no longer change where mail is sent from, put a script or a
  Google tag on public pages, or change the stored keys for the AI model, Google, Zoom,
  video, storage and payments. Before, such an admin could have pointed mail at their own
  server, asked for the operator's sign-in link and reached the operator's console. There
  was no such admin on production. Installs with no operator set are unchanged: an admin
  may still change settings there. (Review note 17.1.)

## [Bookmeet 1.42.0] - 2026-12-05

### Changed
- **On a phone, "Ask for a link" takes the whole screen.** On the Personal links page the
  chat is one row until you tap it; then the conversation and its card fill the screen,
  the box and Send sit just above the keyboard, and "Links" at the top (or your phone's own
  Back) returns you to the list with the conversation kept. On a laptop the chat grows
  where it stands, as long as the conversation.

### Added
- **A mic in the chat box.** Tap it and speak; your words land in the box for you to check
  and send. Nothing is sent until you press Send. Your browser does the listening:
  BookMeet's server never gets the audio and no BookMeet AI key is spent on it. Chrome
  sends the audio to Google's speech service and Safari uses Apple's. Where a browser has
  no speech recognition (Firefox on a phone, older Firefox) there is no mic; where it has
  one that cannot reach a service (Brave), the first tap says so and puts the mic away.

## [Bookmeet 1.41.2] - 2026-12-04

### Security
- Invitation links are no longer written to the request log. This covers the new
  account invitations (`/join/…`) and the existing invitations to join an organisation
  (`/v1/invites/…`, `/admin/invite/…`), which the log's redaction list had missed.

## [Bookmeet 1.41.1] - 2026-12-04

### Fixed
- A meeting type that is off your public booking page now says so honestly: "Not listed ·
  link still works". It was labelled "Hidden", though anyone with its own link can book it.

## [Bookmeet 1.41.0] - 2026-12-04

### Added
- **Invitations.** The operator's console can make a link that lets one named person create
  their own BookMeet account, with the email address the operator gave. The link works once,
  for 14 days, and can be withdrawn. BookMeet sends nothing: the operator passes the link on.

## [Bookmeet 1.40.0] - 2026-12-04

### Changed
- **Hide a meeting type from your public booking page and still offer it to one guest.**
  The switch on a meeting type is now called "Shown on my public booking page", and the
  list marks the hidden ones. A hidden type stays off your booking page and out of links
  where the guest picks the type, but you can name it when you ask for a personal link, in
  Claude, ChatGPT, Telegram, the card's Meeting type picker or the chat in BookMeet.

## [Bookmeet 1.39.0] - 2026-12-04

### Added
- **Ask for a personal link in BookMeet itself.** The Personal links page has a chat: say who
  the link is for and when, in your own words, and you get the same card as in Claude and
  ChatGPT, with the same buttons (meeting type, days and times, show my calendar, create,
  change, cancel). Anything outside your rules still waits for your own tap on the card.
  It runs on BookMeet's AI key and is a feature flag ("Chat on the Personal links page"),
  off by default; today it is on for the operator only.

## [Bookmeet 1.38.0] - 2026-12-04

### Added
- **The calendar card names your meetings.** On BookMeet's calendar card in Claude or
  ChatGPT, each event on your Google calendar is now its own block with its name and time,
  instead of a grey "Busy" stripe. Two events at once sit side by side, all-day events show
  across the top, the card is taller, and tapping a block says it in full (useful on a
  phone or in a week view). The names go to the card only: your assistant still receives
  busy and free times, never what an event is, and nothing is shown to guests. Calendars
  that cannot name events (Microsoft, for now) keep the "Busy" stripes.

## [Bookmeet 1.37.0] - 2026-12-04

### Added
- **"Show my calendar" in the chat draws BookMeet's calendar.** Ask Claude or ChatGPT to
  show your calendar or availability for a day or a week and BookMeet answers with its own
  calendar card: your booking hours, when you are busy and when a meeting could be booked.
  Where cards do not show, the same comes back in words. The assistant is told to use this
  rather than a Google Calendar connector when you are talking about BookMeet or booking,
  and it only ever receives busy and free times, never what an event is.

## [Bookmeet 1.36.0] - 2026-12-04

### Added
- **Limit to available hours.** When a personal link's times run past your hours, one tap
  on the card (Claude, ChatGPT) or on the Telegram panel trims them to the times you are
  normally free, and the link is made without an approval. "Show all the times I asked
  for" puts them back. Assistants can ask for the same with `only_inside_my_hours`;
  BookMeet does the trimming, never the assistant.

## [Bookmeet 1.35.0] - 2026-12-04

### Added
- **Back to links on the card.** A link opened from the list of personal links in Claude or
  ChatGPT has a "Back to links" button, also after changing or cancelling it; the list
  shows the change.
- **The assistant knows which link is open.** Opening a link on the card tells the
  assistant which one, so "cancel this link" in the chat means the link on screen.

### Changed
- One name for one button: Telegram's "Allow outside my availability" is now "Allow
  outside my hours", the same as on the card and in what the assistant is told.

## [Bookmeet 1.34.0] - 2026-12-04

### Added
- **Every action on the link card is a button.** In Claude and ChatGPT, the personal link
  card now has what the Telegram panel has: Meeting type, Days and times, Place, "Allow
  outside my hours" as its own tap, Create link and Discard, and a name box when the
  assistant did not give the guest's name. A made link has Change (it keeps its address)
  and Cancel link. Chat still works alongside; the assistant is told what was tapped.

### Changed
- Telegram's messages name the button as it is written ("Allow outside my availability")
  instead of "Tap Allow".

## [Bookmeet 1.33.0] - 2026-12-04

### Added
- **Send from my Gmail** (switched off; feature `send_from_gmail`). An owner can connect
  their own Gmail under Settings, Notifications, and their guests' confirmations,
  reschedules and cancellations then go out from their address. BookMeet asks Google for
  the send-only permission (`gmail.send`) and reads no mail. If a send fails or the Gmail
  is disconnected, the email goes from the organisation's ordinary sender instead. Sign-in,
  password and approval emails, reminders and the host's own notifications never go this
  way. Off for everyone, the owner included, until switched on: the Google app needs the
  permission added first.

## [Bookmeet 1.32.0] - 2026-12-04

### Added
- **The BookMeet sender.** The service has its own address to send from, set on the server
  (`BOOKMEET_SENDER_ADDRESS`, `BOOKMEET_SENDER_NAME`, and either `BOOKMEET_SENDER_SMTP_*`
  or `BOOKMEET_SENDER_RESEND_KEY`). An organisation with no mail settings of its own sends
  from it, and blanking its settings falls back to it at once, without a restart.
- The operator's console says "BookMeet sender not set" until it is, and shows for each
  account whether its email goes from its own settings, from BookMeet, or not at all.

### Changed
- **An organisation never sends through another organisation's mail settings.** Before, one
  without settings sent through the first organisation's, under its owner's address. Now it
  sends from the BookMeet sender, and nothing until that is set. The first organisation's
  own settings are untouched.

## [Bookmeet 1.31.0] - 2026-12-04

### Changed
- **Platform settings are BookMeet's, not each account's.** On the shared service, every
  organisation but the first is a hosted account. Its Settings no longer show Email, Google
  OAuth, Zoom, Video, Storage, Payments or AI, and those routes answer 403 there: the
  operator sets them once for everyone. Zoom, video and storage are off for hosted accounts,
  and none can set or use an AI key. The first organisation is unchanged.
- **Menus for a hosted account**: Scheduling, Connected apps and its own settings (Profile,
  Notifications, Branding, Tracking). API Keys, Webhooks and the Team section are hidden,
  and their routes, with invitations, answer 403 until plans exist.
- **Personal links work from the first day in a hosted account.** The switch that had to
  be turned on in Settings → AI now follows the operator's flag for the assistant in the
  owner's AI app; no AI model is needed.

## [Bookmeet 1.30.0] - 2026-12-04

### Added
- **Features per account, set by the operator.** The console has a Features section: each
  major feature (assistant in Claude and ChatGPT, Telegram, chat on the booking page,
  notetaker) can be switched for one account or for all accounts at once. A new account
  starts with the assistant in the owner's AI app on (personal links are part of it) and
  Telegram, chat on the booking page and the notetaker off.

### Changed
- In every organisation but the first, feature flags are no longer the owner's to change:
  `GET` and `PUT /v1/feature-flags` answer 403 there, the Feature flags page is hidden, and
  being the owner no longer switches a feature on. The first organisation keeps its
  per-person Feature flags page as before.

## [Bookmeet 1.29.1] - 2026-12-04

### Fixed
- **Creating an organisation no longer runs a small machine out of memory.** `calnode org
  create` held about 150 MB at once (the new database's migration plus two 64 MB key
  derivations), which restarted a 256 MB machine. Memory is now given back between the
  steps; the peak is about 87 MB, and a test fails if it passes 96 MB.

### Added
- The start-up log says whether the operator console can be reached (`operator console
  status=ready`, `off`, or that no owner has the operator address), without the address.

## [Bookmeet 1.29.0] - 2026-12-04

### Added
- **The operator's console** (`/admin/console`): one page listing every account with its
  owner, members, when it was created and when it was last active. Only the service
  operator sees it, named by `BOOKMEET_OPERATOR_EMAIL` and signed in to the first
  organisation as its owner. Everyone else gets "not found".
- **Sign in as**: from the console the operator opens an account's web admin as one of its
  users, to set things up or see what they see. A banner on every page says so, with
  "Return to my account". It ends after 60 minutes, is written to a central log the console
  shows, and never reaches that person's AI apps, Telegram, passwords or API keys.
- Migration 00097 adds `sessions.support_by` and `sessions.support_org`.

## [Bookmeet 1.28.0] - 2026-12-04

### Added
- **A personal link opens the standard booking page**, showing only the times the link
  offers. A link can name one meeting type or leave the guest to pick from all of them;
  each type is offered only where it fits. The guest's name and email are filled in and
  can be changed.
- **One booking per link, and a private address to change it.** After booking, the plain
  link says it has been used. The confirmation email and calendar entry carry the link plus
  a private key: with it the guest can move the meeting within the link's times, or cancel.
  After a cancellation the link can be booked again until it expires.
- Migration 00096 adds `personal_links.all_types`. Existing links are unchanged and open
  the new page.

### Changed
- **Changing a link's times keeps its address.** The guest needs nothing new.
- The AI-app card and the assistant's words agree: the approval button is named as the
  card shows it ("Book anyway", "Allow and create link").
- An approval asked by an AI app with no card reaches the owner on Telegram or by email.
  With neither set up the app is told the owner could not be asked.

### Removed
- **Live Chat and Waiting on you are parked** (owner's decision after the 1.23 to 1.27 test
  run). Gone from the app: the guest's chat on a personal link, the Waiting on you page and
  badge, the AI-app tools `whats_waiting`, `clear_waiting_item` and `answer_guest`, booking
  a time a guest suggested, and the `guest_chat` switch. No data was removed: every table
  stays. Tag `live-chat-1.27.1` holds the last version with them;
  `docs/parked/live-chat.md` says how to bring them back.

## [Bookmeet 1.27.1] - 2026-12-04

### Fixed
- **Personal links made with the guest's email**: the guest page greeted them by asking
  for their email above a "Phone number" box. It now says where the invite will go and
  asks for the phone number, with Skip, which is the step the page was already on.

## [Bookmeet 1.27.0] - 2026-12-03

### Added
- **Waiting on you**: one page in the admin (behind the assistant flag) with everything
  that needs the owner: suggested times and changes to decide, guest notes, approvals for
  bookings outside the rules, new bookings, and links that ran out or are empty. A badge in
  the menu counts what is waiting. Deciding needs the owner signed in; an API key cannot.
- The AI app sees the same list: `whats_waiting` reads it, the new `clear_waiting_item`
  clears news, and every assistant reply says how many things are waiting.

### Changed
- An owner with no Telegram and no email still gets approval requests: they wait on the
  page, and email is sent only when it is set up. (Migration 00095.)

## [Bookmeet 1.26.1] - 2026-12-02

### Fixed
- Starting with many organisations used far more memory than needed and could run a small
  machine out of it.

## [Bookmeet 1.26.0] - 2026-12-02

### Added
- **Organisations**: one service can serve many, each with its own database and data key.
  An existing install becomes organisation 1 where it is, unchanged. New organisations are
  created with `calnode org create`. Public addresses (booking, person and team pages) are
  unique across the service.

### Changed
- `rotate-key` and `recover-key` cover every organisation.
- Organisations after the first cannot add custom code or Google tags to public pages,
  and have no meeting recording (it would use the service's backup storage).
- Connecting a calendar or Zoom account now finishes only in a browser signed in as the
  person who started it.

## [Bookmeet 1.25.0] - 2026-12-02

### Added
- **Feature flags** (Settings > Feature flags, workspace owner only). Switch a major feature
  on or off for each person, or for everyone, without a release, and turn one off for
  everyone at once. Five flags: the assistant in your own AI app (on for everyone), and
  Telegram, the guest chat on personal links, the chat on booking pages and the notetaker
  (on for the owner only, until switched on for others). Booking pages and booking tools
  are never switched off.

### Changed
- For anyone the owner has not switched them on for, Telegram, the guest chat, the booking
  page chat and the notetaker are now off. Decisions that would have gone to Telegram take
  the approval email.

### Fixed
- Claiming a new installation through the sign-up page makes that person the owner, not
  only an admin.

### Database
- Migration `00093` adds the `feature_flag_overrides` table (only adds a table).
- Migration `00094` makes the earliest admin the owner on an installation that has none. It
  changes nothing where an owner exists.

## [Bookmeet 1.24.0] - 2026-12-02

Bookmeet versions (`VERSION`, 1.x) are this fork's own releases; the `0.x` entries below are
upstream Calnode's.

### Added
- **Approval email.** With no BookMeet card and no Telegram connected, an exception or a
  guest's suggested times are emailed to you, with a link to a page where you decide while
  signed in. The booking assistant can now be switched on with email instead of Telegram.

### Fixed
- **BookMeet in Claude and ChatGPT.** A time sooner than the minimum notice is no longer
  called outside your hours. When something is in the way, the card says what kind (notice,
  hours, calendar, buffer) and "Book anyway" books it after your tap. The assistant is told
  how the tap went.
- Apps that show BookMeet's cards no longer offer Telegram or send messages there. The
  connector, cards and replies are named BookMeet.
- The Telegram assistant's booking panel has the same **Book anyway** button, including
  over a calendar clash or its buffer.
- **More times** on the personal link page is a visible button in light and dark, and
  "Suggest another time" sits apart from it, below a divider.

### Database
- Migration `00092` adds the `owner_email_approvals` table. It only adds a table, so an older
  build still runs on the migrated database.

## [Bookmeet 1.23.0] - 2026-11-21

### Added
- **The booking assistant over MCP.** The owner's own AI app (Claude, ChatGPT) can do what the
  Telegram assistant does: list, read, create, change and cancel personal links, check an
  offer before sending it, book a guest directly at one time, answer what a guest left, and
  say what is waiting on the owner.
- **BookMeet cards** in apps that draw them: links, "Show my calendar", Copy, and approvals
  with an **Allow** button. Only the owner's tap approves an exception; an agent's call never
  does.
- Where cards are not drawn, decisions only the owner can make go to their Telegram tap.

## [0.13.0] - 2026-11-03

### Added
- **Greek.** The public surfaces now ship an `el` locale: the booking and manage pages, the
  embed widget, the booking emails and calendar invite text. Locale resolution is unchanged,
  so it is chosen from `Accept-Language`, a `?lang=el` override, or the operator's fallback
  setting, and the switcher lists it automatically. Like every non-English locale here it is
  a contribution rather than a reviewed translation, so the wording is worth a native check
  before it is advertised.

### Changed
- **Dependency maintenance.** Go 1.27.3 build image, `modernc.org/sqlite` 1.61.0,
  `goose` 3.29.0, `x/crypto` 0.58.0, `x/text`, `x/image`, Svelte 5.57.3, Lucide,
  shadcn-svelte, Playwright and vitest-browser-svelte, plus the GitHub Actions majors
  (`setup-go` 7, `cache` 6, `codeql-action` 4, `upload`/`download-artifact` 7/8). No
  application behaviour changed, and there are no database migrations in this release.
- **The visual smoke tests run in CI.** They mount components in a real browser and assert
  computed styles, which is what catches a shadcn `data-state` that lost its variant remap.
  They were previously a manual step and had been skipped for these dependency bumps.
- **The release job can be rehearsed without a tag.** A `workflow_dispatch` with
  `dry_run=true` builds and runs the release steps, then stops before publishing, so a change
  to the release path is no longer first exercised by a real release.

## [0.12.0] - 2026-10-30

### Fixed
- **Microsoft calendars stop treating free and cancelled entries as busy.** Outlook's calendar
  view lists entries that leave the owner available: reminders, all-day holidays from
  subscribed calendars, cancelled meetings still on the calendar, and invitations that were
  declined. Calnode counted all of them, so a single all-day "free" entry could block a
  collective's whole day. None of those block now; tentative, busy, out-of-office and
  working-elsewhere still do, which matches Outlook's own scheduling assistant.
- **The notetaker enqueues jobs again.** Migration 00065 replaced the jobs table's full unique
  index with a partial one over live jobs, and SQLite only accepts a partial index as an
  upsert target when the `ON CONFLICT` clause repeats its predicate. The bare target matched
  no constraint, so every transcribe and summarize enqueue failed. A pending duplicate is
  still pulled forward to run now, a running job is left alone rather than run twice, and a
  finished one starts a fresh run.
- **Slots align to the host's wall clock, not the UTC epoch.** In a timezone offset by half an
  hour or 45 minutes, hourly slots started at :30 or :45 local, so a 09:00-17:00 day never
  offered 09:00; intervals that do not divide a day also drifted from day to day. Alignment
  now counts from local midnight on the lead host's clock, on one shared clock because
  collective and round-robin routing joins hosts on identical instants, and wall-clock
  arithmetic keeps the grid stable across DST changes.
- **A slow mail server no longer drops other hosts' calendar events or the webhook.**
  Post-booking work shared a single 30-second deadline, so a stalled SMTP server could spend
  it before the remaining hosts were handled. Reminders are queued first because they are
  durable and need no calendar, the calendar phase has its own budget, the webhook is
  enqueued after it on an uncancelled context so it still carries the minted link, and email
  runs under a separate budget.
- **Booking checks host calendars concurrently.** Hosts were read in sequence, so the budget
  covered one provider round trip per host and a multi-host event could fail with a calendar
  availability error. Checks now run concurrently and remain all-or-nothing, because a
  partial union would read an unchecked provider's meetings as free time.
- **Reassigning a booking moves the primary seat atomically.** The new host could end up with
  two seats on the same booking. The seat now moves in the same transaction as `host_id`, a
  legacy booking without a seat gets one, and reassigning onto an existing co-host returns
  409 instead of creating a duplicate.
- **Mail sent over SMTP carries `Date` and `Message-ID`.** Messages went out with only
  `From`, `To` and `Subject`. RFC 5322 requires an origination date on every message and
  expects a message identifier; some relays add what is missing, but not all do, and
  receiving servers and spam filters score mail without them as suspicious — so
  confirmations and reminders could land in spam. The identifier's domain comes from the
  configured sender address, falling back to the SMTP host when that address is unset or
  unusable. The Resend transport was unaffected; it sets both headers itself.
- **A plain `docker run` no longer loses stored credentials on restart.** The documented
  first install starts Calnode with no `CALNODE_ENCRYPTION_KEY`. With `BASE_URL` on
  `http://`, the vault treated that as development mode and generated an ephemeral data key,
  so every credential stored in the database — the SMTP password, Stripe keys, Zoom and
  LiveKit secrets, OAuth client secrets — became unreadable at the next restart, while the
  volume made the data look persisted. The only signal was the `BASE_URL` scheme, so a
  production deployment behind a TLS-terminating proxy (`BASE_URL http`, TLS at the edge)
  took the same silent path. A secret is now resolved before the vault opens: an explicit
  `CALNODE_ENCRYPTION_KEY` still wins and writes nothing, an existing key file beside the
  database is reused, and only a genuinely fresh install generates one, written `0600` with
  `O_EXCL` so two starts cannot overwrite each other. An empty key file is now an error
  rather than a cue to generate a replacement.
- **A restore that is missing the encryption key now fails instead of starting fresh over an
  encrypted database.** If the database already holds a wrapped data key but no key file is
  present, Calnode generates one and then refuses to start, because it cannot unwrap the
  existing data key — it never re-keys the data. The generated file is useless: replace it
  with the real key, or set `CALNODE_ENCRYPTION_KEY`, before retrying the restore.
- **An NS8 module release can no longer mix architectures.** The module build pushes each
  architecture to a fixed staging tag (`:build-amd64`, `:build-arm64`) and then assembles the
  multi-arch index from them. The workflow's concurrency group included the git ref, so a
  push to `main` and a release tag — which are cut seconds apart — ran concurrently and
  overwrote each other's staging images, publishing a manifest whose amd64 and arm64 came
  from different releases. This is exactly what happened while cutting 0.11.2: `:edge`
  carried amd64 from the tag (app `0.11.2`) and arm64 from `main` (app `edge`). The release
  tags themselves were coherent; `:edge` was rebuilt. All module publishes now share one
  concurrency group and serialise, with `cancel-in-progress` off so a release build cannot be
  cancelled by an unrelated push. The post-publish architecture assertion is what caught it
  and remains in place.

### Changed
- **The encryption key is persisted beside the database, and must be backed up with it.**
  When Calnode generates the platform secret itself it writes `calnode.key` next to the
  database (`/data/calnode.key` in the container). Litestream replicates the database, not
  that file, so the two must be kept together: restoring the database alone will not start.
  Deployments that set `CALNODE_ENCRYPTION_KEY` in the environment are unchanged and write
  no key file.

### Added
- **Admins can manage every event type, not just their own.** Until now only an event
  type's owner could edit or delete it; admins and the instance owner got the same
  read-only view as an assigned host. A shared round-robin event type owned by a shared
  account could only be changed by signing in as that account. Admins now get an
  *All event types* view (`GET /v1/event-types?scope=all`, ignored for members, like
  bookings' `scope=all`) with an Owner column, and can edit, duplicate and delete any
  event type, including its hosts and questions. The event type stays its owner's: the
  owner does not change, a copy belongs to the same owner, and a Zoom/Teams/Meet location
  without a link is still checked against the owner's connected accounts, not the
  admin's. Members and hosts see exactly what they did before. Event types in API
  responses gain `can_edit` and `owner_id`; `owned` keeps its meaning (the caller is the
  owner). Changes an admin makes to someone else's event type are logged.
- **The published arm64 image is now exercised on native hardware on every PR and every
  publish.** A new `arm64-smoke` job runs on an ARM runner, asserts the image and the
  container really are `aarch64`, checks the app serves over HTTP, and — the part that
  matters for this release — verifies the key file is persisted and that a restart unwraps
  the existing data key rather than generating a new one. On a publish it pulls the exact
  digest the build job produced, so it cannot pass against a stale tag.
- **Calendar invites can be left to your own system.** *Calendar invite → Sent by* gains a
  third choice, *Your own system*. Hosts still get the meeting, with its Meet/Teams link, on their
  own calendar, but the booker is not a guest there, so their calendar provider sends no
  invite, and Calnode attaches none to its emails. For setups that send their own
  confirmation and invite. It needs no email setup; if email is set up, the booker's
  confirmation, reschedule and cancellation emails still go out, without an invite.
  Existing bookings keep the way they were invited.
- **Bookings say how their invite was sent.** The booking JSON (`GET /v1/bookings`,
  `GET /v1/bookings/{id}` and the MCP tools) now includes `invite_delivery` (`calendar`,
  `calnode` or `none`), and webhooks can add it as a payload field. It is not in the
  default field set, so existing webhooks are unchanged.

### Upgrade notes
- **Back up before upgrading.** This release adds migration `00071`, which rebuilds the
  `invite_delivery` column on `bookings` and `event_types` because SQLite cannot alter a
  `CHECK` constraint in place. It is a table rewrite: milliseconds at ordinary data sizes
  (18ms against a small production database), but take a restore point first. The down
  migration maps `none` to `calnode`, so lowering the version after using the new mode is
  lossy for that value.

## [0.11.2] - 2026-10-28

### Added
- **Calnode now ships as a standalone Linux binary, not only a container image.** Every
  tagged release also publishes `calnode_<version>_linux_amd64.tar.gz` and
  `calnode_<version>_linux_arm64.tar.gz`, with `checksums.txt` and the licence, on the same
  GitHub release as the images. Each archive is the exact executable that is inside the
  corresponding image: statically linked, with the admin UI and the IANA timezone database
  compiled in, so it needs no Go, Node or Docker on the host. It is the same build, so the
  binary and the image cannot drift apart. Two things to know before using it: the archive
  does **not** include Litestream, so setting `LITESTREAM_REPLICA_URL` alone starts neither
  backups nor restore — arrange backups separately or use the container — and the host needs
  a CA certificate store for outbound HTTPS.

### Fixed
- **Reminder emails show the workspace logo and banner again** (#168). Confirmations,
  cancellations and reschedules had always displayed them, but reminders did not: the worker
  built the email from `server_settings` directly and skipped the relative-to-absolute step
  the handler performs, leaving `<img src="/branding/logo?v=…">`. Mail clients cannot resolve
  a relative path, so the logo disappeared and the banner never loaded at all. The cause was
  structural — the branding helpers were methods on the HTTP handler, which a separate
  package cannot call — so the brand identity now lives in `internal/branding` and both
  senders use it.
- **The booking page no longer pushes host avatars into the calendar** (#169). With several
  hosts the info panel drew every face, and six hosts overflowed the 240px panel border into
  the calendar column. At most three faces are drawn now, matching the "Wynne, Bob, Cara &
  3 others" wording that already named only three, with a `+N` chip for the rest. Applied to
  both surfaces that draw faces, the booking page and the embed widget.
- **ChatGPT and other MCP clients that require protocol `2026-07-28` can discover the
  server** (#171). `/mcp` answered `server/discover` with supported versions ending at
  `2025-11-25`; a client that asks for the newer version and does not fall back stopped at
  action discovery. The cause was transport mode rather than the SDK, which already knew the
  version but only offers it on a stateless transport. Calnode holds no MCP session state —
  every request is authenticated independently — so the transport is now stateless. Clients
  that negotiate down were never affected.

### Changed
- **Container images build roughly five times faster, with no emulation** (#165). The
  multi-arch build compiled both the frontend and the Go binary under QEMU for arm64, which
  took 11-13 minutes and occasionally hung until the job's six-hour timeout. Neither stage
  needed emulation: the frontend output is architecture-independent and CGO is disabled, so
  both now build on the build platform and Go cross-compiles to the target. A release build
  fell from about 700-800s to about 160s, and the job now has a 60-minute ceiling so a hang
  fails visibly instead of holding for six hours.
- **Security scanning runs on pull requests, not only after merge** (#164). `govulncheck`,
  `gosec` and `gitleaks` ran only on push to `main`, weekly, and manually, so the Go standard
  library advisory that broke the clean-scan claim was already on `main` before anything
  reported it. They now run on every pull request. The OpenSSF Scorecard job is gated to
  `main`, since it refuses any other ref and was producing a red result that meant nothing.
- **Merged pull requests are no longer locked** (#161). The CLA action's default locks every
  merged PR, which silently blocks any later comment or bot action and made a healthy review
  run look broken. The signature record is the committed `cla.json` ledger, which the action
  only ever appends to, so the lock was protecting a duplicate; a new CI check now fails any
  pull request that removes an already-signed contributor.
- **The Go toolchain is 1.26.10** (#163), closing GO-2026-6809 in `crypto/x509`. The
  vulnerability was reachable through the SMTP transport's TLS dial.

### Fixed (NS8)
- **A cloned NS8 instance releases the source's hostname** (#157). The core clone copies the
  volumes and `state/`, which meant a clone arrived holding the original hostname but with no
  route of its own — the route belongs to the source instance — and configuring it with that
  hostname was refused because the source still answered for it. The clone now comes up
  unconfigured, exactly like a freshly added instance, and keeps its encryption key: dropping
  that would have left it with a database it cannot decrypt.
- **The NS8 install guidance no longer claims `:latest` is amd64-only** (#156). Since 0.11.1
  it is a genuine multi-arch index, so pinning a version is recommended for reproducibility
  rather than because `:latest` fails on a Pi.

## [0.11.1] - 2026-10-16

### Fixed
- **Deleting an event type with bookings in its history explains itself.** Calnode
  refuses to delete an event type that has bookings, including cancelled ones, so the
  booking history stays intact — but it answered with a generic "internal error" instead
  of saying so. SQLite reports a constraint declared `ON DELETE RESTRICT` under a
  different code than the default, and Calnode only recognised the default, so every
  delete that hit this guard fell through to a server error. You now get the actionable
  message, and "deactivate it instead" is what it says to do.
- **Round-robin booking no longer picks a host who is unavailable** (#146). A rotation
  booking could assign a host who cannot take the slot; such a host is now skipped.
- **The dashboard stops advertising events you have switched off.** "Your booking links"
  listed archived and deactivated event types. They still answer their booking URL, so the
  list read as live and invited bookings for meetings you had turned off.
- **NS8 module images publish for both architectures.** The release step assembled the
  multi-arch manifest from the runner's local container storage, which on the release
  runner did not contain the images it had just built, so no module release has ever
  published a correct multi-arch image. Arches are now read from the registry, where the
  build already put them. Releases are additionally gated on what actually reached the
  registry — architecture, the `org.nethserver.images` label, and that the app image the
  label names is itself multi-arch — so an amd64-only publish fails the build instead of
  shipping quietly.

### Changed
- **NS8 install docs state what `:latest` really is.** The NethServer module's `:latest`,
  `:0.10` and `:0.10.1` are one amd64-only build: fine on amd64 nodes, and it fails on
  arm64 (a Pi 5, for example). That release predates multi-arch publishing, so each
  architecture was pushed straight onto the public tags. `:edge` is correct on both. The
  docs also say plainly that arm64 has only been exercised under CPU emulation, not on
  real hardware.

## [0.11.0] - 2026-10-15

### Added
- **Directory pages can list event types in a deliberate order.** Set *Directory order* on
  an event type and public person and team pages sort by it, so the meeting you want booked
  first is the one a visitor sees first. Lower numbers come first, equal numbers sort by
  name, and an event with no order set keeps its existing position.
- **Public pages and emails can carry your business branding.** Set once under Settings →
  Branding: a business name, a logo, a banner, and your Privacy and Terms URLs. Both images
  have an opacity control, and the logo's height is set for email (public pages scale it
  up). Applied to the directory, booking and manage pages, and to emails.
- **Calendar invites can come from Calnode instead of the host's calendar.** A new
  per-event-type setting, *Calendar invite → Sent by*. The default is unchanged: the host's
  connected calendar invites the booker, from the host's own address. Choose *Calnode* and
  the booker's invite comes from your workspace's email sender (Settings → Email) instead,
  so no host's personal address reaches them, and a team can book under one name. Hosts
  still get the meeting, with its Meet/Teams link, on their own calendar. Needs email set
  up. Existing bookings keep the way they were invited.
- **RSVP tracking for invites Calnode sends.** With Resend receiving set up (Settings →
  Email → RSVP tracking), a booker's Yes / No / Maybe is read from their calendar reply,
  shown on the booking, and sent as a new `booking.rsvp` webhook event. Calnode sets up the
  Resend webhook itself (manual steps as a fallback) and needs a full-access Resend API
  key. Each invite gets a private reply address, and an answer only counts when Resend
  verified it came from that booking's booker.

### Security
- **Go toolchain 1.26.9, and the Docker image builds with Go 1.27.2.** Both close 12
  published Go standard-library vulnerabilities that `govulncheck` reports as reachable
  from Calnode: GO-2026-6599 and GO-2026-6600 (`html/template`); GO-2026-6603,
  GO-2026-6610, GO-2026-6611, GO-2026-6612 and GO-2026-6617 (HTTP/2 in `net/http`);
  GO-2026-6605, GO-2026-6609 and GO-2026-6613 (`net/http`); GO-2026-6607 (`crypto/tls`);
  and GO-2026-6608 (`net/textproto`). `go.mod` moves from `toolchain go1.26.6` and the
  builder image from `golang:1.27.1-alpine`. No code or dependency change.

## [0.10.1] - 2026-09-29

### Added
- **NethServer 8 module (`packaging/ns8`).** Calnode ships as a one-click NS8
  app: host-based Traefik route with cluster TLS, SQLite on a persistent
  volume, generated encryption key preserved across reconfigures, and release
  tags that pin module and app to the same version. Preview-grade: installed
  and configured paths are covered by robot tests but no live node has run
  one end to end yet — see `packaging/ns8/README.md`.

### Fixed
- **Public booking lookup is now rate-limited.** `GET /v1/bookings/{id}` needs no
  auth by design (it carries no PII), but it was the one public route outside
  any rate limiter — an enumeration free-for-all. It shares the manage-token
  bucket now.
- **CalDAV connect failures no longer distinguish error classes.** Refused vs
  timeout vs TLS vs auth failures were surfaced verbatim to the member form, a
  usable LAN-scan oracle. The form returns one generic message and logs the
  detail server-side; timing side-channels are accepted as residual.
- **CalDAV no longer sends Basic credentials on cross-origin redirects.** A
  redirect to another origin now drops the Authorization header instead of
  forwarding the app password to a server the user never configured.
- **A short `GOOGLE_CLIENT_ID` no longer panics at boot.** The startup log
  sliced the first 20 characters unconditionally; unset-or-short values
  crashed the process instead of logging the usual "not configured" warning.
- **Video room explains host takeover instead of silently dropping controls.**
  Sharing the host link lets anyone take over as host, and the demoted side
  just lost its controls with no explanation. Host-link holders are now warned
  pre-join not to share it, and a demotion names who took over with a reclaim
  hint for owners.

## [0.10.0] - 2026-09-27

### Security
- **Moving or cancelling a CalDAV booking no longer sends another account's app password
  to the server holding the event.** A host can connect several CalDAV accounts, and
  rescheduling or cancelling authenticated as whichever account was the destination at
  the time, not the one the event was written to. After a host moved their destination
  from an account on one server to an account on another, every reschedule or cancel of
  an older booking sent the new account's username and app password to the old account's
  server. A server that refused them left the calendar unchanged and the reconciler
  retried, sending them again every sweep for a cancelled booking and until the end time
  for a moved one. A server that answered 404 instead was taken at its word: the event
  counted as already gone and stayed where it was.

  Update and cancel now authenticate as the account that holds the event, found from what
  the booking stored: the calendar recorded at creation, or failing that the connected
  calendar whose URL contains the event's URL (same scheme, host and port). If no single
  account can be established, nothing is sent, and the reconciler logs one warning and stops
  retrying that event rather than refusing it again every sweep; the event stays where it
  is. Hosts who moved a
  CalDAV destination between accounts on different servers should consider rotating the
  app password of the account they moved to.
- **A booker's email address is validated where it enters, and is never written into an
  email header unparsed.** The `To:` header was the one header field assembled from
  caller-supplied input with no encoder in front of it: `buildRaw` parsed each recipient
  with `net/mail` and, when that failed, appended the raw string anyway, so a CR/LF inside
  an address would have ended the `To:` line and started a header of the sender's
  choosing. Subject and the `From` display name already go through `mime.QEncoding`
  (which renders CR/LF as `=0D`/`=0A`) and attachment filenames through `%q`.

  Not exploitable as shipped: `Send` issues `c.Rcpt(to)` before `DATA`, and `net/smtp`
  runs `validateLine` inside `Rcpt`, refusing any CR or LF - so a CRLF-bearing address
  aborted the exchange at `RCPT TO` and never reached the body. That protection is
  incidental, lives one call away in the standard library, and covers only this
  transport. `buildRaw` now refuses an unparsed address (and an empty recipient list)
  outright, returning `mailer.ErrInvalidRecipient` before anything is dialed; the
  rejected value is kept out of the error, which is logged.

  The public booking paths validate at intake rather than relying on the mailer: the REST
  handler (`POST /v1/bookings`) answers 400 "email must be a valid email address", and
  the shared core behind the conversational assistant's `book` tool and the MCP
  `create_booking` tool checks the address before it persists anything. Both store the
  parsed bare address, so a pasted `Bob <bob@example.com>` is recorded as
  `bob@example.com` - a small deliberate behaviour change, matching what the hourly
  throttle, the per-invitee cap and the `To:` header already assume they hold.
### Added
- **Sign out everywhere.** `POST /v1/auth/sessions/revoke-all` ends every session you
  have except the one you asked from, so losing a laptop no longer means waiting out a
  30-day cookie. Pass `{"user_id": "..."}` and an admin can do the same for someone
  else: an admin may revoke a member, only the owner may revoke another admin, and the
  owner's own sessions can only be ended by the owner.

  It also revokes that person's MCP OAuth tokens, which is the part that makes it an
  offboarding tool rather than a convenience. A connected agent authenticates with a
  bearer token and not the session cookie, so ending the sessions alone would have left
  it holding exactly the access that was just withdrawn.
- **Canadian French (`fr-CA`) on the booker-facing surfaces.** A visitor whose browser asks
  for `fr-CA` now gets Canadian French rather than the France copy; `fr` and `fr-FR` are
  unaffected. It is the first regional locale, and a separate file rather than a fallback
  because the differences are real: `courriel` rather than `e-mail`, `reporter`/`report`
  rather than `reprogrammer`, `renseignements personnels` (the Quebec statutory term) rather
  than `données personnelles`, no space before `!` `?` `;` where France puts one, and CLDR
  itself spells July `juill.` here against `juil.` in France.

  ⚠️ **The wording is an unreviewed draft**, like every non-English locale in this
  repository: the structure is verified by the same three guards (same keys, printf-verb
  parity, date tables cross-checked against CLDR), but no native Canadian French speaker has
  read the copy. Corrections are welcome and easy to merge — see CONTRIBUTING.

- **`FRAME_ANCESTORS`: embed the admin UI in your own console.** Space-separated origins
  (`https://console.example.com 'self'`); when set, `/admin/` sends
  `Content-Security-Policy: frame-ancestors <list>`. The public booking pages are
  untouched and still deny framing outright — this is about the console, not the pages
  that take card details.

  Two deliberate refusals. An entry that is not `https://host[:port]` or `'self'` stops
  the app booting rather than being ignored, because a browser drops a source list it
  cannot parse, which would leave the admin UI *more* embeddable than the setting being
  unset. And no `X-Frame-Options` is sent beside it: that header has no allow-list form,
  so the only value it could carry is `SAMEORIGIN`, which browsers honour instead of the
  CSP and would break the embedding this exists for.

- **Per-person and team booking pages.** A handle set in profile settings buys
  `/u/{handle}`: every public, active event type the person owns or hosts, with
  duration, location and price per type. Teams get `/team/{slug}` with their types
  plus a member roster linking to each member's page. Archived users 404, and handles
  are slugified, unique, and cleared by blanking the field. Answers
  [#94](https://github.com/Calnode/calnode/issues/94).
- **Custom-hours date overrides take several blocks.** A date override used to hold a
  single window while weekly rules take as many as you like, so a split day (open
  morning and afternoon around a mid-day appointment) had no honest expression. Dates
  now hold any number of custom blocks; a blocking override replaces the customs on
  its date, an exact duplicate still 409s, and the list flags blocks that overlap
  and merge. Answers
  [#95](https://github.com/Calnode/calnode/issues/95).
- **SMTP through a separate relay address.** Some providers require the SMTP session
  to open against a relay host distinct from the mail domain: the relay address is
  now configured explicitly instead of derived. Thanks
  [@marijnbent](https://github.com/marijnbent) ([#65](https://github.com/Calnode/calnode/pull/65)).

### Fixed
- **SMTP email works with servers that offer AUTH LOGIN but not AUTH PLAIN.**
  Calnode previously used PLAIN for every authenticated SMTP connection, which
  failed against servers such as Microsoft 365 that advertise `LOGIN XOAUTH2`
  after STARTTLS. It now prefers PLAIN when offered and uses LOGIN otherwise.
  LOGIN requires TLS, and servers offering neither supported method return a
  clear error.
- **Rescheduling on the manage page works again.** Its slot list called an `esc()`
  helper that only ever existed on the booking page, so any day with availability
  threw before rendering and could not be rescheduled. The helper is now defined
  on both surfaces.
- **Removing a member no longer 500s on booking history, and no longer leaves
  their MCP tokens valid.** `booking_hosts.user_id` had no `ON DELETE` action;
  both it and the token tables now cascade. The upcoming-booking guard covers
  group seats too, and primary-host history (past or present) blocks with a 409
  naming reassignment instead of failing in SQL.
- **Cancelling a paid booking cannot double-refund.** The refund row is claimed
  with a conditional update before Stripe is called, the call carries an
  idempotency key, and a Stripe failure reverts the claim so a later cancel
  retries instead of silently keeping the money.
- **A lost confirmation email is retried once and then flagged, not just logged.**
  Confirmation sends get one retry; a final failure sets `confirm_failed` on the
  booking, surfaced on the booking JSON for follow-up.
- **The slots response says when its busy data is incomplete.** A provider outage
  used to read as free time while booking stayed fail-closed, offering slots that
  could not be sold. Slots now carry `degraded: true`, and all three booking
  surfaces show a warning.
- **Rescheduling or cancelling after a destination change acts on the provider that
  holds the event.** The booking stored which calendar its event was written to but
  not which provider wrote it, so a destination move handed old event ids to a
  provider that never issued them: silent orphans one way, endless reconciler
  retries the other. Each host event now stamps its provider at creation; updates
  and cancels prefer the stamp, then id recognition (CalDAV URLs), then the current
  destination for pre-stamp rows. Answers
  [#58](https://github.com/Calnode/calnode/issues/58).
- **The calendar picker no longer drops calendars past the first page.** Microsoft
  requested `$top=100` calendars once and Google `maxResults=250` once, so anything
  beyond silently vanished: unreachable for conflict checks and unchoosable as the
  destination. Both listings now follow `@odata.nextLink` / `nextPageToken` to the
  end. Answers [#59](https://github.com/Calnode/calnode/issues/59).
- **The Zoom setup text no longer promises that an unpublished app works for "your own
  team".** Zoom only lets users inside the Zoom account that owns an unpublished app
  authorize it, so a member with their own Zoom account was refused on a Zoom error page
  that Calnode never sees. Settings → Zoom now says so, and `DEPLOY.md` gains a Zoom
  section with Zoom's three ways around it (same account, beta sharing, publishing) and
  the link-only fallback that needs no Zoom app. Answers
  [#35](https://github.com/Calnode/calnode/issues/35).

- **A CalDAV event is moved or deleted even after the destination moves to Google or
  Microsoft.** The event was handed to the new destination's provider, which could not
  find an id it never issued, so the event stayed on the CalDAV calendar at its old time,
  or after its booking was cancelled. A CalDAV event id is the event's URL, which is now
  enough to route it back to the CalDAV provider whatever the destination is.
- **Microsoft calendars can be chosen as the one bookings are written into.** Since 0.5.0
  the calendar picker marked every Microsoft calendar "(read-only)" and disabled its Book
  option. The calendar list read Graph's `canEdit` but left it out of `$select`, so Graph
  never returned it and every calendar decoded as not writable. It is now requested, and a
  test fails if that request omits any property the response decodes.
- **Cancellations name who cancelled.** The bookings page sent a hardcoded "cancelled by
  admin" reason that the server stored verbatim, so a member cancelling their own booking
  emailed as an admin cancel. The server now composes "Cancelled by {name}" from the
  authenticated caller and ignores the client string; booker manage-link and system
  cancels keep their own reasons. Answers
  [#90](https://github.com/Calnode/calnode/issues/90).
- **The dashboard lists every booking link instead of crowning one.** With several event
  types it showed a single "Your booking link" pointing at whichever came first. One
  event type keeps the single-link box; several render a per-type list with names, copy
  buttons, and the profile page link once a handle is set. Answers
  [#93](https://github.com/Calnode/calnode/issues/93).
- **A rescheduled LiveKit meeting gets fresh join links.** Room names are stable but the
  signed URLs expire past the meeting end, so rescheduling past the original date left
  every stored link dead. Reschedule now re-mints both links on the same room with an
  expiry past the new end before the emails go out. Answers
  [#98](https://github.com/Calnode/calnode/issues/98).
- **A second Microsoft account no longer replaces the first.** Entra tenants omit the
  `preferred_username`/`email` claims by default, so the account identifier came back
  empty and saving the new connection deleted the old one. Calnode now requests the
  `profile` and `email` scopes, falls back to the stable `tid:oid` pair, and refuses the
  connection with an actionable error rather than storing an empty dedup key. Answers
  [#99](https://github.com/Calnode/calnode/issues/99).
- **External calendars are rechecked before a booking is created.** Availability was
  computed, then the booking was written without re-reading the providers, so an event
  landing in the gap double-booked. Creation now rechecks and fails closed with
  provider failures distinguished. Thanks
  [@marijnbent](https://github.com/marijnbent) ([#66](https://github.com/Calnode/calnode/pull/66)).

## [0.9.0] - 2026-09-10

### Added
- **Duplicate an event type.** `POST /v1/event-types/{slug}/duplicate`, and a Duplicate
  action on each row of the event-types list. Closes
  [#17](https://github.com/Calnode/calnode/issues/17).

  The copy carries everything that hangs off the original - intake questions, host
  assignments, event-type-specific availability rules, the reminder schedule, and the
  custom email subjects and notes - as a single transaction, so a half-built copy can
  never be left behind. It is created inactive, under a generated `<slug>-copy` (then
  `-copy-2`, `-copy-3`, …) slug, and keeps `price_cents`/`currency` verbatim: zeroing a
  copied price is how a paid meeting quietly starts selling for nothing. Bookings are not
  copied.
- **Empty days and minimum-notice gaps now explain themselves** on all three booking
  surfaces (booking page, manage/reschedule page, embed widget). Closes
  [#20](https://github.com/Calnode/calnode/issues/20).

  A day with nothing on it names the day, and the host when the event type has exactly
  one, instead of the bare "No available times." that never said whether another day would
  help. And when `min_notice_minutes` is what removed the nearest starts, the surfaces say
  so rather than leaving the visitor to guess - the most common "why can't I see those
  times".

  The engine decides that, not the front ends: `GET /slots` gains
  `min_notice: {minutes, dates}` listing the booker-local days the policy actually cost
  something. A start that is simply in the past, one a booking took away, and one no host
  pool could satisfy are all excluded, so the explanation never appears attached to the
  wrong cause. Three new/changed keys in all eight locales.

### Fixed
- **Constraint violations are recognised by SQLite's error code rather than by its
  English message.** Thirteen call sites asked `strings.Contains(err.Error(), "UNIQUE
  constraint failed")`, and SQLite reports a PRIMARY KEY collision
  (`SQLITE_CONSTRAINT_PRIMARYKEY`, 1555) with that exact message while giving it a
  different code from an ordinary unique violation (`SQLITE_CONSTRAINT_UNIQUE`, 2067).
  The text could not tell the two apart, so nothing that needed to distinguish them
  could.

  `db.IsUniqueViolation`, `db.IsCheckViolation` and `db.IsForeignKeyViolation` answer
  from the driver's code, falling back to the message only for an error that arrives
  without its driver type still attached. A driver error whose code does not match is a
  definite no rather than a fall-through, so an error cannot be classified by whether
  its text happened to contain an English phrase.

  Each class is provoked against the real schema in a test rather than constructed by
  hand, including the primary-key case, which is the one a code match written from the
  message alone would get wrong.

- **`TRUSTED_PROXY_CIDRS`: per-IP rate limits that work behind a CDN.** Rate limits key
  on the TCP peer, which is right for a directly-reachable instance and useless behind a
  fronting CDN, where every visitor arrives from the same handful of addresses and shares
  one bucket. List the networks you control, a fronting CDN's own ranges included, and
  the client IP is taken from `X-Forwarded-For` walked right to left past those hops.

  Nothing changes if you do not set it: a header from a peer you have not listed is still
  not read at all, because it is a value the client chose. Within the header the *leftmost*
  entry is likewise client-chosen, so the walk stops at the rightmost address one of your
  proxies actually observed, and a malformed hop ends the walk on the peer rather than
  being stepped over. Repeated `X-Forwarded-For` field lines are joined in order rather
  than only the first being read, so a client's own line in front of a proxy that adds a
  second one cannot hide the hop that matters. Single-value vendor headers (`CF-Connecting-IP`, `X-Real-IP`,
  `True-Client-IP`) are never read, from any peer: the setting names networks rather than
  CDNs, and a plain reverse proxy in the list forwards whatever the client sent.

  Follow-ups on the above: the empty-day message keeps its call to action as well as
  naming the day ("No available times on Monday, 14 September. Try another date."), in
  all eight locales; the minimum-notice line gets its own `.notice-hint` style, a shade
  darker than the placeholder text it used to be indistinguishable from; and the notice
  gap is now computed only for callers that asked for it, so the MCP tool and the booking
  assistant stop paying for a presentation aid they never render.

- **An event type's booking link can be renamed until its first booking.** `PATCH
  /v1/event-types/{slug}` now accepts `slug`, and the editor exposes it as "Booking link".
  Refused with 409 once bookings exist, because by then the link is in circulation and
  somebody's manage link resolves through it. Mainly this is what makes a duplicate
  usable: it arrives as `<slug>-copy` and there was previously no way to give it a real
  name short of deleting and recreating it.

- **An event type can no longer be created in a state the editor refuses to save.** Three
  related fixes: creating one without a location defaulted to Zoom without checking whether
  the owner had connected Zoom (it now falls back to in-person, which needs nothing);
  `PATCH` validated the location whenever the request mentioned it, which the editor does on
  every save, so a stored value the current rules reject locked the operator out of every
  other field (it now validates only when the location actually changes); and the demo
  seeder wrote `link` with no URL, so a demo visitor's first edit failed on a field they had
  never touched.

### Removed
- `BookingLogic.bookableDayKeys` and `book.html`'s `bookableDates`, which were written in
  0.8.0 and never read by anything.

## [0.8.0] - 2026-09-03

### Added
- **Booked times can be shown struck through instead of hidden.** Off by default, and
  enabled per event type under Visibility. Requested in
  [#14](https://github.com/Calnode/calnode/discussions/14), tracked as
  [#19](https://github.com/Calnode/calnode/issues/19).

  For a public-hours use case - an intro call, a clinic, a tutor - a visibly busy
  calendar communicates demand, and an empty-looking list reads as "nothing here". It
  stays off by default because the slots endpoint is public and unauthenticated, so
  turning it on makes a host's booked hours legible to anyone with the link. That is a
  fair trade when the hours are already public and a privacy regression when they are
  not, so it is never inherited by upgrading.

  Only starts a booking or calendar conflict removed are shown. Times outside the host's
  working hours are never rendered, and times withheld by the minimum-notice rule are
  never shown as taken - nobody booked those, and saying so would corrupt the signal the
  feature exists to send. Booked times cannot be selected on any surface, and agents
  using the MCP tools or the booking assistant continue to see only bookable times.

  `GET /v1/event-types/{slug}/slots` gains a `taken` array for opted-in event types,
  absent otherwise. Event types gain `show_taken_slots` (migration 00057).

## [0.7.0] - 2026-09-03

### Added
- **Filter and page the bookings list.** The bookings page now filters by event type,
  host, team and status alongside the existing Upcoming/Past and Mine/All toggles, and
  pages through results 25 at a time instead of rendering everything at once. Requested
  in [#15](https://github.com/Calnode/calnode/discussions/15), tracked as
  [#18](https://github.com/Calnode/calnode/issues/18).

  `GET /v1/bookings` gained `event_type`, `host`, `team`, `status`, `when`, `from`,
  `to`, `order`, `limit` and `offset` query parameters, and its response now carries
  `total`, `counts` and the active `limit`/`offset` beside `items`. MCP `list_bookings`
  gained `team_id`, `limit` and `offset`, and returns `total`.

### Fixed
- **A running instance now reports which commit it is.** `/version` reported
  `commit: unknown` on every container, because the image is built from a copied
  source tree with no `.git` for the Go toolchain to read VCS metadata from. That was
  survivable while only tagged releases were deployed; it is not now that branch
  images can be, since those report `version: dev` and nothing else identified the
  build. The commit is stamped explicitly at build time instead.
- **Webhook deliveries are no longer kept forever.** Nothing ever purged
  `webhook_deliveries`, so on a busy instance the table grew for the life of the
  deployment, inside the SQLite file Litestream replicates offsite. The worker now
  sweeps finished deliveries after 30 days, alongside the five other tables it already
  purged. Only rows that reached `success` or `failed` are removed: a pending delivery
  still has a job pointing at it, and deleting one would turn a deliverable webhook
  into a permanent failure. The deliveries view only ever showed the 50 most recent, so
  nothing visible changes.
- **`status=cancelled` returned nothing, on every surface.** Both booking list queries
  hardcoded an exclusion of cancelled bookings and then filtered on top of that result,
  so asking for cancelled bookings could never match anything - including through the
  MCP tool whose own schema advertises `cancelled` as a valid value. There was no way at
  all to view a cancelled booking. An explicit status now replaces the default exclusion
  instead of being applied after it; omitting it still hides cancelled bookings.
- **Filtering by host missed the meetings that person attends but doesn't lead.** The
  host filter compared `bookings.host_id` only, while visibility has always counted a
  user as hosting a booking if they are the primary host *or* an assigned host. Group
  meetings someone was on were therefore invisible when filtering to them.

### Changed
- **Bookings are selected in SQL rather than in the browser.** `GET /v1/bookings` and
  MCP `list_bookings` previously loaded every booking the caller could see and then
  filtered and sorted the result in Go or in Svelte, running follow-up queries whose
  `IN` clause held every booking id returned, against a single-connection pool. Both now
  share one filtered, ordered, paginated query.
- **Indexed the bookings list.** The only indexes on `bookings` both led on `host_id`
  and were partial, so every listing planned as a full scan plus a temporary B-tree
  sort of the whole matching set to return one page. Paginating the API alone would
  have made the response smaller without making the work smaller. `(start_at, id)` and
  `(event_type_id, start_at, id)` (migration 00056) turn the page query into an index
  walk that stops at the limit. The Upcoming/Past counts are an aggregate and still
  scan by design.

## [0.6.0] - 2026-08-30

### Fixed
- **Slot interval is now configurable, and defaults to the meeting length.** Reported as
  "bookable timeslots are always 30 minutes apart regardless of duration" (#13). Interval
  and duration are deliberately separate settings - interval is how often a booking may
  *start*, duration is how long it *runs* - but the interval was not exposed anywhere in
  the admin UI, so every event type was stuck on the schema default of 30 unless you drove
  the REST API by hand. It now appears in the event-type editor, and new event types
  default it to their duration instead of a fixed 30, which was the wrong guess in both
  directions: a 15-minute event offered slots every 30 minutes, and a 90-minute one offered
  starts it could not honour. **Existing event types keep their stored value** until edited.
- `slot_interval_minutes` is validated on create and update. Slot generation refuses a
  non-positive interval, so a `0` previously left an event type with no bookable times and
  nothing explaining why.

### Added
- **The Connected apps page now shows the MCP connector URL, with a copy button.** It
  listed what was connected but never said how to connect anything: the only guidance was
  in the empty state, referred to "its URL" without showing one, and vanished once the
  first app was approved.

## [0.5.0] - 2026-08-26

### Fixed
- **"calendar connection not found" when choosing where bookings are written.** The
  destination endpoint looked the account up by its `calendar_connections` row id, but that
  id is recreated on every OAuth token refresh - and opening the calendar picker can trigger
  one - so a page loaded moments earlier held a dead id. Now keyed on the account identity,
  as the calendar endpoints already were.
- **Disconnecting a calendar could silently do nothing.** The same stale-id lookup, but its
  miss branch returned success, so the API answered `204` having deleted nothing and the
  account simply stayed on the page with no error. Now keyed on account identity, and a
  genuinely unknown account is reported rather than swallowed.
- **Disconnecting left the account's calendar selections behind.** `connection_calendars`
  has no foreign key on purpose (one would cascade-delete a user's selections on every token
  refresh), so disconnect flows have to clear the rows themselves - and none did, despite
  migration 00049 stating they did. Reconnecting the same address silently inherited stale
  picks, including a write target pointing at a calendar the user may no longer have.
- **The public booking page rendered blank for any event type with a dropdown
  question.** `book.html` built the dropdown's placeholder with `.T` inside the questions
  range, where the dot is the question rather than the page, so the template aborted
  partway through writing the response. The result was a **200 with correct headers and a
  truncated body**: everything up to the dropdown was present and the calendar, the slot
  picker and every script were silently missing, so the event type could not be booked at
  all. Introduced in 0.3.0 with the i18n work and not caught because no test rendered a
  select question.

## [0.4.0] - 2026-08-24

### Added
- **Email can now be delivered over Resend's HTTPS API instead of SMTP.** Set a Resend
  API key under Settings → Email and mail goes out over port 443. This exists because
  **several hosting platforms block outbound SMTP on their cheaper plans** (Railway below
  Pro among them) by dropping the packets rather than refusing the connection - which
  looks like a hang, then like a wrong password, and cannot be fixed by changing any SMTP
  setting. Ports 25/465/587/2525 are all affected and it is not provider-specific.
- The transport follows the credentials you supply: an API key selects HTTPS, otherwise
  SMTP, otherwise nothing. It does **not** probe and silently switch. Settings → Email
  badges which path is actually live, so filled-in SMTP fields are never mistaken for SMTP
  delivery, and "Remove key" switches back.

### Security
- **All three image uploads now check dimensions before decoding.** The 5 MB body limit
  bounds bytes on the wire, not pixels: a highly compressed PNG of 30000x30000 is a few
  hundred KB and decodes to gigabytes. Both the logo and banner endpoints now read the
  image header first and reject anything over 25 megapixels. The branding logo and banner
  are admin-only, but **the user avatar upload is not** - any authenticated member could
  send a ~160 KB file that decoded to hundreds of megabytes, and an out-of-memory kill
  takes down the process holding the single SQLite connection. It did not need a malicious
  user either: a genuine large camera photo is well under 5 MB compressed.

### Fixed
- Checkbox answers in the admin bookings list are matched liberally. Answers are
  canonicalised to `yes`/`no` on the way in, but rows created before that landed hold
  whatever the surface sent (the embed widget sent `Yes`), and a strict comparison rendered
  those as **No** - the opposite of what the guest ticked, which matters for consent
  checkboxes. Historic rows now display correctly without rewriting stored data.
- Branding uploads read the content-type sniff buffer with `io.ReadFull`. A short read
  could hand the sniffer a truncated prefix and reject a valid image.
- **A failed SMTP dial could hang for ~2 minutes.** `defaultSMTPTimeout` was applied only
  after the connection was established, so the dial itself fell back to the OS SYN-retry
  limit. Against a host that drops SMTP packets this stalled the background job queue,
  which shares a single SQLite connection, delaying every queued email behind it; the
  email test button also appeared to hang rather than fail.
- The email test button now explains failures instead of reporting "failed to send test
  email". An unreachable server names the platform-block possibility and points at the API
  key; a timeout after connecting points at the port/TLS mode; provider rejections are
  shown verbatim.

## [0.3.0] - 2026-08-20

### Added
- **Multi-language public surfaces (8 locales).** The booking page, the manage
  (reschedule/cancel) page, the embed widget, all four emails, the calendar invite
  title/description, and the conversational booking assistant are now translated into
  **English, Spanish, French, German, Italian, Portuguese, Dutch and Swedish**. The
  locale is negotiated from `Accept-Language` (so `de-AT` resolves to `de`), overridable
  by a footer language switcher (`?lang=`), with an operator-configurable fallback
  language in Settings → Branding for visitors whose language is not shipped.
- **The booker's locale is stored on the booking** (migration 00051), so later emails -
  reminders, cancellations, reschedule notices - arrive in the language they booked in
  rather than the language of whoever triggered the send. Host-facing sends stay English.
- **Editable assistant greeting** (migration 00052) and **fallback-language setting**
  (migration 00053).
- Adding a language requires **no code change** - dropping
  `internal/i18n/locales/<code>.json` in place is the entire task; the switcher, the
  fallback dropdown and the public API payload all read `SupportedLocales()`. See
  `docs/ARCHITECTURE.md` §23.

### Fixed
- Paid (Stripe) bookings always sent English email regardless of the language the booker
  used, because the confirmation query did not select the stored attendee locale.
- **Required checkboxes were not enforced.** A custom question of type `checkbox` marked
  required could be submitted unticked, on both the booking page and the embed widget.
  Now enforced client- and server-side, and the stored answer is canonicalised to
  `yes`/`no` instead of varying by surface.
- The public event-type endpoint returned language-dependent content without a `Vary`
  header, so a shared cache could serve one visitor's language to another.

### Notes
- **Non-English translations are LLM drafts without native review.** Structure is
  verified in CI (key parity, printf-verb parity, and a CLDR cross-check of the date
  tables against `Intl`); wording is not. Corrections via PR are welcome.
- The **built-in video room and the admin UI remain English-only.**

## [0.2.3] - 2026-08-18

### Security
- Bumped the Go toolchain from 1.26.5 to 1.26.6, closing 8 known stdlib CVEs
  (`net/http`, `encoding/xml`, `encoding/asn1`, `golang.org/x/net/idna`) that were
  reachable from Calnode's own code paths (CalDAV free/busy parsing, DB schema
  version checks, Zoom/Google HTTP clients).
- Bumped `golang.org/x/image` to v0.45.0, closing a VP8L (WebP) decode
  memory-exhaustion CVE (GO-2026-6222) reachable through the branding logo/banner
  upload endpoints, which accept WebP images.

### Added
- **Banner option on the Branding settings page.** Same upload/crop/opacity flow
  as the logo, shown full width below the logo (matching the email content
  container and the public booking form's width) on the booking page, manage
  page, and confirmation emails. Hidden entirely when not set; independent of the
  logo (either, both, or neither can be shown).
- A small link to the GitHub releases page in the admin sidebar footer, so
  self-hosted operators always have an easy way to check what version they're
  running against. The released Docker image now stamps its actual version at
  build time (`-ldflags -X buildinfo.Version=...`), which it previously didn't -
  every image, including past tagged releases, reported "dev".

## [0.2.2] - 2026-08-12

### Security
- **Fixed a LiveKit host-control leak.** For a booking held on a host's connected Google or
  Microsoft calendar, the calendar event added the attendee as a guest — and the provider then
  sent its own native invite email using that event's Location, which was the host's
  *privileged* join link. An attendee opening that invite (not Calnode's own confirmation email,
  which was never affected) got instant host controls in the room. CalDAV bookings were not
  exposed (its ICS never listed the attendee as a scheduling participant, so no native invite
  was ever sent). If you've run LiveKit bookings with a Google- or Microsoft-connected host
  before this release, treat any prior host links as having been shared more widely than
  intended.

### Fixed
- The SMTP mailer had no timeout past the initial connection — a stalled or misconfigured
  server (e.g. a port/TLS-mode mismatch) could hang a send indefinitely, surfacing in the admin
  UI as "Send test email" stuck on **Sending…** forever with no error. Now bounded to 30s (or
  the caller's own deadline, if shorter).
- `Settings → Google OAuth` now warns when the page is being viewed at a different domain than
  the server's configured `BASE_URL` — the usual cause of `redirect_uri_mismatch` after moving
  to a custom domain without updating `BASE_URL` to match.

### Added
- **Storage setup instructions.** `Settings → Storage` had a status badge but no real
  instructions for configuring the recording/backups bucket; now shows a full numbered guide
  (provider suggestions, exact env vars, including `LITESTREAM_ENDPOINT`/`REGION` which weren't
  documented anywhere before). `.env.example` documents the full `LITESTREAM_*` set for the
  first time, and the previously-undocumented `MICROSOFT_CLIENT_ID`/`SECRET`/`TENANT` set.
- `Settings → Video` now explains when meeting recordings need the storage bucket set up, with
  a link straight to `Settings → Storage`.
- The Recordings page's "no notes yet" message now says precisely which of the notetaker's three
  requirements (recording on, a Deepgram key, an LLM configured) is missing, instead of a
  generic message that only ever mentioned the first.

[0.2.2]: https://github.com/Calnode/calnode/releases/tag/v0.2.2

## [0.2.1] - 2026-08-12

Compliance and admin-UX polish.

### Added
- **AI-disclosure notice** on the booking-assistant chat panel ("Book by chat"), pinned above
  the conversation and visible before the first message, satisfying the EU AI Act's Article
  50(1) requirement that a person be told they're talking to an AI. Shown on both surfaces
  the assistant appears on: the hosted booking page and the embeddable widget.
- **Google and Microsoft now show up on the Calendar page even when unconfigured.** Previously
  an instance with no OAuth credentials for a provider simply omitted it from "Connect a
  calendar," with no indication it was ever an option. Each now renders a clearly-labelled
  "Not set up on this instance" row with a next step — a link to Settings → Google OAuth, or
  to the Microsoft setup docs.

[0.2.1]: https://github.com/Calnode/calnode/releases/tag/v0.2.1

## [0.2.0] - 2026-07-24

Adds per-account calendar selection and a set of admin-UX refinements from early user feedback.

### Added
- **Per-account sub-calendar selection.** Each connected account (Google, Microsoft 365, CalDAV)
  can expose several calendars; a per-connection **Manage calendars** picker chooses which are
  checked for conflicts, and free/busy honours the selection. Accounts connected before upgrading
  keep their existing behaviour (their bound calendar stays checked).
- **Out-of-office date ranges** in availability — block a multi-day span in one step.
- **Event-type archiving** with an Active / Archived filter, replacing outright deletion for
  event types you want to keep but hide.
- **Upcoming / Past filter** for bookings, keyed on the booking end time.
- Users can edit their own display name from the profile page.
- Calendar connections whose OAuth grant has been revoked or expired are now flagged
  **"Reconnect needed"** instead of surfacing a generic provider error.

### Changed
- Simplified the favicon to the plain logomark (dropping the rounded-square badge), matching
  the sign-in and invite marks.

### Fixed
- Corrected the Google OAuth redirect path in `.env.example`.

[Unreleased]: https://github.com/Calnode/calnode/compare/v0.2.2...HEAD
[0.2.0]: https://github.com/Calnode/calnode/releases/tag/v0.2.0

## [0.1.0] - 2026-07-23

First tagged, pinnable release. Calnode had already been running in production before
this tag — `0.1.0` marks the start of versioned releases and published, immutable
image tags (previously only `:latest` and commit SHAs existed).

Highlights of what ships in `0.1.0` (see the [README](README.md) for the full list):

- Event types, DST-correct availability, team routing (fixed / round-robin / collective / priority)
- Google Calendar, Microsoft 365 / Outlook, and CalDAV (iCloud / Fastmail / Nextcloud) — native free/busy + event write-back
- Sign in with Google / Microsoft, email + password, or passwordless magic-link
- REST API (88 endpoints) + API keys, HMAC-signed webhooks configured via API
- Native **MCP server** compiled into the binary (stdio + Streamable HTTP; OAuth 2.1)
- **Conversational booking** ("Book by chat"), BYO-LLM, off by default
- **Paid bookings** via Stripe Checkout (pay-then-book, auto-refund on cancel)
- **Zoom** (per-host OAuth) and **built-in video meetings (LiveKit)** — in-browser rooms, host controls, recording to your Litestream backup bucket, recording consent, and an AI notetaker (Deepgram transcript → LLM notes), consumable via MCP tools + webhooks
- Embeddable Shadow-DOM booking widget
- Envelope encryption at rest; SQLite WAL + optional Litestream point-in-time backup
- Multi-arch image (`linux/amd64` + `linux/arm64`)

[0.1.0]: https://github.com/Calnode/calnode/releases/tag/v0.1.0
