package handler

import (
	"context"
	"errors"
	"time"
)

// BookMeet's own video rooms (LiveKit) are not offered (owner's decision, 2026-12-05; see
// docs/parked/built-in-video.md). Nothing was removed: the room, its routes, recording and
// the tables are all still here, and a booking that already has a room keeps it. What is
// off is the offer: a meeting type can no longer be given the "livekit" location, and the
// video server can no longer be set in Settings. Meeting links come from Google Meet, Zoom,
// Teams or a pasted link instead.
//
// The switch is this one field, off unless SetBuiltInVideoOffered(true) is called. Nothing
// in the product calls it; tests do, to show the parked path still works.

// errBuiltInVideoNotOffered is what a request that tries to use the offer is told.
var errBuiltInVideoNotOffered = errors.New("BookMeet's own video rooms are not offered. Choose Google Meet, Zoom, Microsoft Teams or a video link")

// SetBuiltInVideoOffered switches the offer of BookMeet's own video rooms.
func (h *Handler) SetBuiltInVideoOffered(on bool) { h.builtInVideo = on }

// builtInVideoOffered reports whether a meeting type may be given BookMeet's own video
// room and the video server may be set.
func (h *Handler) builtInVideoOffered() bool { return h.builtInVideo }

// BuiltInVideoLeftovers counts what still points at BookMeet's own video while it is not
// offered: meeting types whose location is the video room, and meetings still to come that
// have a room. Numbers only, for the start-up log, so the owner can be told what to move.
func (h *Handler) BuiltInVideoLeftovers(ctx context.Context) (eventTypes, upcomingBookings int, err error) {
	if err = h.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM event_types WHERE location_type = 'livekit'`).Scan(&eventTypes); err != nil {
		return 0, 0, err
	}
	err = h.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM bookings
		WHERE livekit_room != '' AND status != 'cancelled' AND end_at > ?`,
		time.Now().UTC().Format(time.RFC3339)).Scan(&upcomingBookings)
	return eventTypes, upcomingBookings, err
}
