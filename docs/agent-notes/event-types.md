# Event types

Moved here unchanged from the root `CLAUDE.md`. The root file lists when to read this.

## Event types: slot interval is not the duration

`slot_interval_minutes` = how often a booking may **start**. `duration_minutes` = how long it
**runs**. Deliberately independent (a 45-min meeting offered on the hour is valid). New event
types default the interval to the duration; existing ones keep what is stored, so a change of
default is never retroactive. `slots.Generate` refuses a non-positive interval, so create and
update both validate it - an unvalidated `0` yields an event type with no bookable times and
no explanation. Reported as issue #13, where the setting being absent from the admin UI looked
exactly like duration being ignored.

Keep the editor's floor aligned with the API's (`>= 1`). A stricter client-side minimum makes
an event type configured below it via the API unsaveable from the editor, even when the person
is editing an unrelated field.

**The general rule, learned twice:** the admin editor submits the WHOLE form on every save,
so validating a field merely because the request mentions it validates fields the operator
never touched. Any event type holding a stored value the current rules reject then becomes
unsaveable entirely, with an error pointing at something unrelated. Validate on **change**
(effective value vs stored), not on **mention**. Rows reach those states legitimately: a
provider disconnected after the fact, a duplicate that inherited one (#22), a seeder writing
straight to the table, or a create path that defaulted the field before a rule tightened.

The other half of the same rule: **anything written without validation must be valid by
construction.** `CreateEventType` skips `validateLocation` when it defaults the location,
because there is no request field to blame an error on - so every branch of
`smartDefaultLocation` has to return a type the owner can actually host at. It used to end
at an unconditional `"zoom"`.

## "Shown on my public booking page" (`is_public`)

`is_public` means listed, never bookable: `bookableEventType` gates on `is_active` only.
Off, a type is left off the public booking page, the directory, `list_event_types` and a
personal link where the guest picks from all the owner's types (`personalLinkTypes`,
`shortestOfferType`). The owner can still name it (1.40.0): `offerType`, the card's picker
(`card_meeting_types`, marked `hidden`) and the Telegram assistant's list include every
active type, so a hidden type can be offered to one guest on a personal link or booked for
a guest. `TestHiddenType_canBeOfferedOnAPersonalLink`. A new list a stranger can see
filters on `is_public`; a new list only the owner sees does not.
The admin never calls such a type "hidden" on its own: the list says "Not listed · link
still works" (Maya's review note 15). Making it unbookable at `/book/<slug>` would reverse
the "listed, never bookable" rule above and is the owner's decision.


## Google Meet: the link comes from the host's Google Calendar

A meeting type whose location is `google_meet`, with no link typed in, gets its link from
Google: `createHostEvents` asks for a conference on the event it already creates for the
primary host (`AddMeet`, `conferenceDataVersion=1` in `internal/gcal/events.go`), and the
answer is saved as the booking's `location_value`. Everything the guest gets reads that one
value: the confirmation, BookMeet's own `.ics`, the webhook, `get_booking`. It needs only the
calendar permission already asked for.

- **A move keeps the link** because `moveCalendarEvents` patches the same event. Never
  delete and re-create an event to move it. **A cancel removes the event**, and the Meet goes
  with it.
- **Saving without a Google Calendar is refused** unless a link is typed in:
  `validateLocation` checks that the owner's destination calendar is Google
  (`CanAutoGenerate`). The words are "Connect Google Calendar to add Meet links", the same on
  the page and in the error. Keep them the same.
- **`location_value: null` on a PATCH means "leave it as it is".** The editor sends `""` for
  an empty field, and empties the field when the kind of location changes
  (`frontend/src/lib/event-type-location.ts`). Before 1.46.0 it sent null, the old kind's
  phone number stayed, and a switch to Google Meet failed as "enter a valid Google Meet
  link".
- The link is made after the booking is saved, in the background. `create_booking` and
  `book_for_guest` answer before it exists; `get_booking` has it.
- `internal/handler/meet_link_internal_test.go` holds all of this with a stand-in calendar
  (`inviteProvider.meetLink`). It cannot prove Google itself answers with a link.
- Known gaps, not built: if Google answers without a link (conference still "pending") or
  the call fails, the guest's email carries the typed-in fallback link or none, and nothing
  re-sends it. The save check looks at the owner's calendar; a round-robin host without
  Google gets no Meet link.

## The location list shows what works (`location_options`, 1.47.0)

`locationOptions` (`internal/handler/location_options.go`) is the one list of locations a
meeting type can have, in page order (Google Meet first), each with `works` and, when it
can't, `needs` (`connect_google`, `connect_microsoft`, `connect_zoom`, `not_available`). It
is worked out for the meeting type's **owner** and sent on the single meeting type GET. The
admin greys what doesn't work and shows the next step (`locationChoices` in
`frontend/src/lib/event-type-location.ts`); it never greys the type a meeting type is saved
with.

- **It must agree with `validateLocation`** for an empty link: "works" means saving it with
  nothing typed in is accepted. `TestLocationOptions_agreeWithWhatSavingAccepts` saves each
  one and compares. Change one, change the other.
- **A new kind of location** is added in `locationOptions` and `LOCATION_LABELS`, not in the
  page.
- The server still accepts Zoom, Meet or Teams with a pasted link through the API and for a
  meeting type that already has one. The page steers a new pasted link to "Video link".

## A person's event types are their own (J, 2026-12-05)

Nobody lists, opens or changes another person's event type: not an admin, not the account's
owner, on the page, the API or the MCP tools. `canManageEventType` is the one rule (owner
only); `listEventTypesQuery` and `getEventTypeQuery` return what the caller owns or hosts;
`mcpOwnTypes` narrows `list_event_types` and `get_event_type` the same way. `?scope=all` is
ignored. Upstream Calnode let any admin edit every type (discussion #155): do not bring that
back in a merge. When group or round-robin types are built, hosts get a "Shared with me"
list, and a host's rights are added in `canManageEventType`.

## A person's bookings are their own (J, 2026-12-05)

The same rule for bookings. Nobody lists, opens, moves or cancels a booking they do not
host: not an admin, not the account's owner, on the page, the API or the MCP tools.

- `GET /v1/bookings` always pins `ListFilter.ViewerID` to the caller (primary host or a host
  seat). `?scope=all` is ignored for everyone. Cancel, move and answers by id are the primary
  host's; anyone else gets the same 404. `mcpCallerScope` gives a signed-in MCP caller no
  "full access", whatever their role (only the local stdio operator has it). Upstream Calnode
  let admins see and cancel everything: do not bring that back in a merge.
- **The one exception is archiving a member** (`reassign.go`): an admin lists, reassigns or
  cancels that member's upcoming meetings, through routes that name the member
  (`POST /v1/users/{id}/upcoming-bookings/{bookingId}/cancel`). Never widen
  `POST /v1/bookings/{id}/cancel` for it.
- **One chip mapping.** The Bookings page lists by three chips: Upcoming, Past, Cancelled.
  `booking.GroupOf` (`internal/booking/list.go`) is the only place that decides which, and
  every status, known or not, lands in exactly one: cancelled is Cancelled; anything else
  is Upcoming until the meeting ends, then Past. `groupSQL` is the same rule for SQLite.
  A new booking status needs a line in `TestGroupOf_everyStatusIsInExactlyOneGroup` and in
  `TestBookingsPage_everyStatusIsUnderExactlyOneChip`; never add a status dropdown ("Any
  status" once hid cancelled bookings). The server sends each row's `group`; the page
  works out no time itself.
- **Search and dates are on the server**, because the list is paged: `q=` (guest name,
  guest email, meeting name), `range=` (named ranges are days in the person's own time
  zone, `bookingsDateRange`). `counts` is each chip's number for the search and dates in
  force, so the page can say where the matches are.
- **The saved view.** The chosen chips are the person's own, in `users.bookings_view`
  ("upcoming,past"), sent as `view` by `GET /v1/bookings` and saved by
  `PUT /v1/bookings/view` (`bookings_view.go`), the same shape as the Personal links
  page's. Unknown values are refused on save and dropped on read; an empty or broken value
  reads as Upcoming. The route is behind `NotForSupport`. Dates and the search are not saved.
- **Words.** "Cancel" on a button only ever cancels a booking or a link. Backing out of a
  dialog or a form is "Close", "Back" or "Keep it as is" (`ConfirmDialog`'s default is
  "Keep it"), and an X only ever closes: a row's Move and Cancel are word buttons.

The Event Types list has two switches per row, **Active** and **On booking page**
(`is_public`), both saved from the list. There is no "not listed" pill.
