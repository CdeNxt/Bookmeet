# Parked: BookMeet's own video rooms (LiveKit)

Not offered since 1.45.0 (owner's decision, 2026-12-05, spec part E1): "LiveKit video is not
a feature I want to offer to start." Nothing was removed. Meeting links come from Google
Meet, Zoom, Microsoft Teams or a pasted link.

## What is off

The offer, and only the offer. One switch, `Handler.builtInVideoOffered()` in
`internal/handler/built_in_video.go`, off unless `SetBuiltInVideoOffered(true)` is called.
Nothing in the product calls it.

- `validateLocation` refuses `location_type = "livekit"` on create and on a change of
  location. A meeting type that already has it stays editable (validation is on change,
  see `event-types.md`) and can be moved away.
- `DuplicateEventType` gives the copy "in person" instead of the room.
- `PATCH /v1/settings/livekit` refuses a new or changed server (409). Removing one works.
  `GET` carries `offered: false`.
- The admin app: the location picker leaves it out unless the meeting type already has it,
  where it reads "BookMeet video (no longer offered)" with a notice. Settings has no
  "Video" entry; the page at `/settings/video` says it is not offered. The notetaker
  settings were on that page and are hidden with it: it only ever transcribed recordings of
  these rooms.
- Start-up logs `built-in video is not offered` with two numbers: meeting types still set to
  it and upcoming meetings with a room (`BuiltInVideoLeftovers`).

## What stayed, on purpose

- Every table, column and migration (`livekit_*` in `server_settings`, `bookings.livekit_room`,
  `recordings`, the notetaker's tables). Never drop them.
- The room page, its assets, every `/v1/livekit/*` route, recording, the webhook, the
  notetaker and its MCP tools (`get_meeting_notes`, `get_transcript`). A meeting that already
  has a room can still be joined, and its links are re-made on a reschedule.
- A configured video server is still loaded at start-up, for those rooms.
- A new booking on a meeting type still set to the room: gets a room if a server is
  configured, otherwise the booking succeeds with no link, as before. Move such types to
  another location.
- `docs/agent-notes/livekit.md` and `docs/VIDEO.md` describe how it all works.

## To bring it back

Call `h.SetBuiltInVideoOffered(true)` where the handler is built (`internal/server/server.go`),
put the "Video" entry back in `frontend/src/routes/settings/+layout.svelte`, and drop the
filter on the location picker in `frontend/src/routes/event-types/[slug]/+page.svelte`.
`TestBuiltInVideo_theParkedOfferStillWorks` shows the server side still works when on. On
the hosted service decide first who may use it: the video server is one install-wide
setting (see `organisations.md`), and the question of a changed server URL keeping its
saved secret (review note 22) comes back with it.
