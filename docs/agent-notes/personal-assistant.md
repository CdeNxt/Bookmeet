# Personal booking links and the personal booking assistant

Moved here unchanged from the root `CLAUDE.md`. The root file lists when to read this.

## Personal booking links (Bookmeet; the personal booking assistant's foundation)

A personal link is made by an owner for one named guest, limited to windows the owner chose
(each day its own), one active booking at a time. Data layer: `internal/personallink` (tables `personal_links`,
`personal_link_windows`, migration 00083). Where it meets the shared cores:
`internal/handler/personal_link.go`. The original design is in the owner's vault, `Feature Requests/personal-booking-assistant.md`.
The naming is "personal link" throughout because `invites.go` already means calendar invites.

- **The windows are a filter on what the engine found, never a second source of availability.**
  `personalLinkSlots` calls `computeSlots` and drops what the windows do not cover;
  `bookPersonalLink` calls the booking core. Do not compute free time for a link anywhere else.
  It asks `computeSlots` for no optional outputs, like the other agent-facing callers.
- **Single use is `Claim`, not a status check.** Claim is one guarded UPDATE that succeeds for
  exactly one caller; `bookPersonalLink` claims before it books, releases if the booking fails
  and marks booked when it succeeds. Reading the status first and booking second is the race
  this exists to prevent. A claim older than two minutes is treated as a dead attempt.
- **`outsideWindows` skips the window check and nothing else.** It is for a time the guest
  suggested and the owner approved. The time must still be bookable. Booking over a calendar
  clash on the owner's say-so is a later step and needs its own path.
- **Expiry is applied on read** (`load`), and not to a link in `proposed`: suggested times can
  fall after the offered windows, and the owner's answer must still be able to book.
- **The URL token is stored twice on purpose:** `token_hash` to find the link, `token_enc` so
  the owner can be shown the same link again when a guest loses it.
- **In person:** the link's confirmed address goes through `createBookingForSlugWith`, which
  follows `CreateBooking`'s in-person handling step for step. Keep the two in step. It needs
  an event type with `allow_in_person`.
- Not handled yet: event types with required intake questions (the link books with no
  answers), and inactive event types (`loadBookableEventType` refuses them). An unlisted
  one (`is_public = 0`) is bookable by link: `is_public` means listed, not bookable.

## Personal booking assistant: switch and Telegram connection (Bookmeet)

Settings → AI has a second card for the assistant. Server side: `assistant_settings.go` and
`internal/telegram` (a hand-rolled Bot API client). What the assistant does with a message
or a button tap is the next section.

- **The bot answers only linked chats.** A chat is linked by spending a one-time code made in
  Settings (`/start <code>`). Strangers, groups and unlinked chats get no reply at all, not
  even a refusal. Never add a reply path that runs before the `telegram_links` lookup.
- **A delivery is Telegram's only if it carries the registered secret**
  (`X-Telegram-Bot-Api-Secret-Token`, compared in constant time). Without it the webhook
  answers 404; with it, always 200, because Telegram re-sends what it is not thanked for.
- **The bot token is in every Bot API URL, and Go's transport errors quote the URL.**
  `telegram.Client.call` strips it; do not log or return a raw error from a new call site
  that bypasses it (`TestClient_errorsNeverCarryTheToken`).
- **A key is stored only after Telegram accepted it and the webhook was registered**
  (`connectTelegram`). The JSON field is a pointer: omitted keeps the key, `""` disconnects.
- **"Enabled" is not "active".** `assistantActive` also needs a connected bot and a live AI
  model, either of which can go away after the switch was flipped. Switching on is validated
  on change, not on mention, so re-saving an already-on switch is never blocked.
- **`TELEGRAM_WEBHOOK_BASE_URL`** names the address Telegram delivers to when the public one
  is behind a login Telegram cannot pass. Staging needs it: `staging.bookmeet.date` sits
  behind Cloudflare Access, so point it at the `fly.dev` address.
- v0 uses one dedicated bot per copy. Opening this to customers needs one shared bot plus a
  relay (owner's vault, DECISIONS 2026-11-11); keep Telegram behind `getTelegram()` so that
  swap stays a plumbing change.

## Personal booking assistant: the owner's side on Telegram (Bookmeet)

`assistant_owner.go`. The owner messages the bot; the model works out a guest, a meeting
type, days and times; the owner confirms on a details panel. The guest's side is the next
section.

- **The model's only way to act is `show_details`, which shows a panel. Creating a link and
  booking happen on a button tap, never from model output.** A tap is callback data handled
  by `tapDraft`; no model reads it. Do not add a tool that creates, books or cancels by
  itself: `cancel_link` only asks, and the tap cancels.
- **Everything the model hands over is validated in `toolShowDetails` before the owner sees
  it,** and a refusal is returned to the model as "error: ... ask the owner ...", so it asks
  instead of showing a broken panel.
- **Dates come from a calendar table in the prompt, and times stay in the owner's zone on
  the draft** (`draftWindow`: a date plus minutes). They become instants once, in
  `createLink`. Do not have the model compute dates or offsets.
- **One exact time:** with the guest's email it is a direct booking (`bookDirect`, through
  `createBookingForSlugWith`, no personal link); without one it becomes a link whose single
  window is exactly the meeting's length. The owner gets the booking's manage link.
- **Places:** the model passes `place_query`; `searchPlaces` (Google, the same key as the
  booking page) returns options and the owner taps one. The model never writes an address.
  Without a Places key the place is taken as typed and the panel says it is unchecked.
- **One live panel per owner.** A new panel strips the buttons from the old one; a tap on a
  closed panel answers "no longer active". Work for one owner is serialised (`ownerLocks`).
- **Assistant work runs off the webhook request** (`assistantRun`), so Telegram is answered
  at once. Tests set `assistantInline`.
- **The guest's page is the standard booking page (1.28.0)**, `personal_link_page.go`:
  `GET /i/{token}` (pick a type, or straight to the one the link names),
  `/i/{token}/t/{slug}` (`renderBookPage` in link mode), `/t/{slug}/slots`, `POST /i/{token}/book`.
  Slots come from `linkSlotsFor`, the booking from `bookLinkType`; both are the shared cores.
  A link whose times or types cannot be read shows "this link has changed", never the
  owner's full availability.
- **A link names one type or all of them** (`all_types`, migration 00096). All means every
  active, public, free type, and only those with an in-person option when the link has a
  place. `personalLinkTypes` is the one list; the offer check uses the shortest of them.
- **One active booking per link.** While `booking_id` is set the plain link says it is used
  and points at the confirmation email. `linkStanding` reopens the link when that booking was
  cancelled (`Reopen`), until the link expires.
- **Rescheduling and cancelling need the key:** `/i/{token}/k/{key}`, where the key is the
  booking's manage token and must belong to the link's own booking (`linkBookingFromRequest`).
  `manageURLFor` writes that address into the confirmation, reschedule email and calendar
  entry. `/manage/{key}` for a link booking redirects there. A move must land on a start
  `linkSlotsFor` still offers (`linkAllowsMove`), checked in `RescheduleByToken` too, so the
  old address cannot be used to step outside the link. After the times pass only cancel is left.
- **Changing a link keeps its address** (`personallink.Change`, `changeLink`). A booked link
  stays booked with the new times, so the guest can move within them. `Replace` is no
  longer called by the handlers.
- **Who may make links** goes through `personalLinksAllowed`, the single entitlement point.
  It returns true for everyone during the beta.
- The prompt (`ownerAssistantRules`) is code-owned, like `assistantBaseRules`.
- Not built: a meeting topic on a direct booking (bookings have nowhere to keep one), and
  per-meeting length or location.

## The guest's chat page and what the owner heard from it: parked

Removed in 1.28.0 (`docs/parked/live-chat.md`): the chat on `/i/{token}`, held items, the
end-of-chat message, booking a time a guest suggested. Rules from those sections that still
hold:

- **`bookingExtras.OwnerApproved` is the one path that books over the owner's own rules and
  calendar,** and it exists only behind the owner's "Book anyway" tap on a direct booking
  (`bookDirectAnyway`, `approveDirectNow`). Never set it from a guest's action, a model's
  output or an agent's call. It still refuses a past time and another Bookmeet booking
  starting at the same instant.
- **`errCalendarClash` reads and matches as `errSlotUnavailable`** on purpose: code that
  words an error for a booker or an agent cannot tell a calendar clash from any other
  unavailable time. Only `errors.Is(err, errCalendarClash)` learns the reason.
- **A booking only claims an invitation when one will arrive** (`guestWillBeEmailed`:
  Bookmeet's email is set up, or the host's calendar invites the guest).
- **Telegram messages to the owner and the model's prompt stay English.** Do not route them
  through the guest's locale.

## Personal booking assistant: exceptions to the owner's availability (Bookmeet)

The owner can let a meeting go outside their own rules. Everything here is behind
Settings → AI → "Allow exceptions to my availability" (`assistant_exceptions`, on by
default). Off, links keep to the owner's usual hours and the assistant only reports.

- **Days without times get the owner's usual hours.** The model passes a window with only a
  date when the owner named days but no times; `toolShowDetails` fills it from
  `usualHours` (the weekly rules for that meeting type, with date overrides) and leaves out
  days the owner does not work. The model is told the usual week (`usualWeek`) but never
  invents times. Only days off and no times is an error that tells the model to ask.
- **Times the owner explicitly asks for outside those hours are confirmed first.** The panel
  flags them ("outside the times you take meetings") and Create is refused until the Allow
  tap. Once confirmed, the link's windows are the hours for that meeting: it offers every
  time inside them the owner is not busy for. `linkException` (link made so, OR the setting
  on now) feeds `slotsWanted.OwnerException` in `personalLinkSlots` and `OutsideRules` when
  it books, read each time, so turning the setting on fixes a link already sent.
- **A direct booking (one exact time) has one button.** "Book it" when nothing is in the
  way; "Book anyway" when the minimum notice, hours, the calendar or its buffer is
  (`bookDirectAnyway`, which waives what the panel showed and redraws on anything new).
  Only a booking starting at the same instant cannot be waived. The MCP card does the same.
- **When the setting is what blocks a meeting, the owner is told before any guest is**
  (`exceptionsOffHint`): on the panel, when Create is refused, and in the empty-link message.
  Keep that true for any new path where the setting can leave a link with nothing to offer.

- **How far ahead the owner takes bookings (`max_future_days`) never applies to a meeting
  they arranged** - a personal link, a direct booking, a guest's suggestion they book. It is
  a rule for the public booking page. `slotsWanted.OwnerArranged` and
  `bookingExtras.OwnerInvited` drop it; the panel no longer warns about it. A link that
  was refused for it showed the guest "I'm having trouble" (the engine rejects a date range
  wholly beyond the horizon), which is how this was found. Hours and notice still need the
  owner's tap.
- **Three separate waivers, and only the owner sets any of them** (`bookingExtras`):
  `OutsideRules` sets aside the owner's hours, minimum notice and booking horizon and KEEPS
  the calendar check; `OwnerApproved` also books over what the calendar shows;
  `OverBookings` (with `OwnerApproved`) lets it overlap another Bookmeet booking. Never set
  one from a guest's action, a model's output or an agent's call.
- **An exception on a link is `OutsideRules`, not more.** `slotsWanted.OwnerException` asks
  the engine for every hour of every day, no notice, no horizon, and the result is then
  narrowed to the link's windows as always. The windows filter the engine; they are never a
  second source of availability. A time the owner is busy for is still left out and still
  does not book. No public or agent-facing caller may set `OwnerException`; making it the
  default for an owner-made link is the owner's own setting.
- **No link is created with nothing to offer.** `analyse` (via `windowSlotCounts`) counts, per
  window, the times the engine offers with and without the owner's rules, and sets
  `Offerable` (what the link would really offer) and `Checked`. The Create tap runs `analyse`
  again, because the calendar may have filled, and refuses when the calendar could not be
  checked or `Offerable` is 0. The panel names fully busy days. `analyse` reads the calendar,
  so it runs when the times change and at the tap, not on every redraw.
- **Empty links are found before guests find them.** Every tenth sweep (`emptyCheckEvery`),
  `sweepEmptyLinks` counts the open, unbooked links (`OpenUnbooked`) and tells the owner
  once per link (`MarkEmptyTold`, `empty_told_at`) when one has nothing left. Each count asks
  the engine and the calendar, which is why it is not every minute.
- **`OwnerInvited` lifts the per-guest booking limits** for a booking the owner asked for (a
  personal link, a direct booking, an approved suggestion). Those limits stop guests
  over-booking themselves; they were blocking the owner's own invitations.
- **Conflicts are named for the owner only** (`timeVerdict.Conflicts`): another Bookmeet
  booking by event type and guest, a calendar event by its title
  (`calendar.BusyEventLister`, implemented for Google; other providers say "something on your
  calendar"). A title is the only calendar content this program reads. It goes into the
  owner's Telegram message and nowhere else: not the guest's chat, not a model's prompt, not
  `assistant_messages` (`reportChat` keeps the named lines out of what it remembers).
- **Booking over another Bookmeet booking** needs `CreateParams.AllowOverlap`. Two bookings
  for one host still cannot start at the same instant (the unique index), and the owner is
  told when that is the reason.

## Personal booking assistant: links that run out, and the admin list (Bookmeet)

- **A link that runs out unused is announced to the owner once** (`sweepRanOut` →
  `tellRanOut`, on the one-minute sweep): which meeting, how far the guest
  got, and a "New link" button. `MarkExpiryTold` is the once-only guard; it is taken before
  the message is sent. A link that ran out more than three days ago is marked and never
  announced, so connecting Telegram late does not bring a pile of old news. The button
  (`l|n|<id>`) reopens the offer in the panel or asks for new times; it creates nothing.
- **Admin → Personal links** (`personal_link_admin.go`, `frontend/src/routes/personal-links`)
  is the same log, read-only apart from Cancel. The list never carries a token: the address
  is fetched for one link on a click (`GET /v1/personal-links/{id}/url`) and only while the
  link still works. Making and changing a link stays with the assistant, where the offer is
  checked against the owner's availability first. The nav entry shows when the assistant is on.
- **A booked link's row carries its booking, and the Bookings page's own actions** (1.43.0).
  The list adds who booked, when they booked and the meeting's start and end, read from the
  booking, never copied onto the link. Reschedule and Cancel on the row are the Bookings
  page's: one panel and one dialog in `frontend/src/lib/components/bookings`, used by both
  pages, sending the same two requests (`PATCH /v1/bookings/{id}/reschedule`,
  `POST /v1/bookings/{id}/cancel`). **Never give the links page its own version of either,
  and never a links-only endpoint for them**: `booking-actions.test.ts` fails if a page
  stops using the shared pair or calls the endpoints itself, and
  `TestBookedLink_sameActionsAsAnyBooking` holds the server to the same result and mail for
  a link's booking as for any other. So the owner may move a link's booking outside the
  windows the guest was offered, exactly as on the Bookings page (the guest's own moves stay
  inside them, `linkAllowsMove`).
- **A link's card reads in two seconds** (J, 2026-12-05). The card is
  `frontend/src/lib/components/personal-links/LinkCard.svelte` (tested in a real browser
  beside it); its words come from `frontend/src/lib/personal-links.ts` (tested beside it).
  - Line 1 is the guest, the meeting's length (`duration_minutes` from the list: the booked
    meeting's own, else the meeting type's; none for a link open to any meeting type) and,
    at the right, "Status:" with **one pill**: Not opened yet, Opened, Booked, Expired or
    Cancelled. `linkPill` is the only place that decides: proposed and followup read Opened
    (the guest wrote back, so they opened it), claiming reads Booked, replaced and anything
    unknown read Expired. No other status words go on the card. `pillGroup` ties each pill to
    its filter chip; a test holds the two together.
  - **Every time carries a word; no bare times.** Booked: "Meeting: ..." in green, then
    "Booked <day>". Not booked: "Can book: ..." ("Offered: ..." once the link no longer
    works), or "N time slots, <days>" which opens the list (`offerSummary`: one slot, or the
    same hours one a day, is one line; anything else is counted). "Opened <day>". A booked
    card folds what was offered under "Times offered (N)".
  - Say **"time slots"** to a person, never "windows" (the code and the API still say windows).
  - **"Cancel" only ever means cancelling a booking or a link.** Backing out is an X named
    "Close", "Back" or "Keep it as is" (the shared reschedule panel says "Keep it as is").
  - The card stacks below `sm` and wraps; do not put `truncate` on it. Buttons are words:
    Move and Cancel on a booked card, Copy link and Cancel link on one that still works, none
    on a link that no longer works.
  Dates on this page are words, never figures: `dayWords`, `whenWords`, `timeSpanWords`,
  `dayRangeWords` ("Tue 9 Dec", the year only when it is not this one); a new screen uses
  the same.
  "Outside your usual hours" is an amber tag shown only when true: the list's
  `outside_hours` (and each window's) comes from `linkWindowsOutsideHours`, which asks the
  booking core's own rule (`withinHostHours`) about each window against the owner's hours as
  they are now. It reads rules only, never the calendar. Do not show the tag from
  `outside_availability`: that is a permission on the whole link (made while "Allow
  exceptions" was on, or allowed with the owner's tap), true of links whose times are all
  inside the owner's hours. On a **booked** card the tag is about the meeting itself:
  `booked_outside_hours`, the same rule asked about the booking's start and end
  (`bookingOutsideHours`). The offered time slots say nothing about the meeting that was booked.
- **A cancelled booking gives its link back wherever the link is read** (`linkAfterCancel`):
  the guest's page, the admin list and the AI app's link tools all call it, so none of them
  says "booked" for a meeting that is off. It is the one place that applies "one active
  booking per link" after a cancel; a new reader of links calls it too.
- Details panels older than two weeks are deleted (`tidyDrafts`).

### The page's filter and saved view (1.49.0)
- A link is in one of three groups: `open` (open, proposed, followup), `booked` (booked,
  claiming), `past` (everything else). `linkGroup` in `frontend/src/lib/personal-links.ts`
  is the only place that decides; the chips, the search and the empty state all use it.
- The chosen groups are the person's own, in `users.personal_links_view` ("open,booked"),
  returned as `view` by `GET /v1/personal-links` and saved by `PUT /v1/personal-links/view`
  (`personal_link_view.go`). Unknown values are refused on save and dropped on read; an
  empty choice is the default (open and booked), so the page is never empty by choice.
- The route is `NotForSupport`: a support session looks, it does not rearrange.
- Filtering is done in the browser over the list the server already sent: the list is one
  person's own links, so there is nothing to withhold. If the list is ever paged, the
  filter and search must move to the server with it.

## What a guest typed never goes into the assistant's history

`assistant_messages` rows with role `event` are replayed to the model as the owner's side of
the chat. Write them with the owner's own name for the guest (`l.GuestName`), never with text
a guest typed. Text a guest typed that is shown to the owner goes through `clipTyped`.
