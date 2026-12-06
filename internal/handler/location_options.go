package handler

import "context"

// LocationOption is one choice in a meeting type's location list, with whether it can
// work for the meeting type's owner as things stand.
//
// "Works" for Google Meet, Teams and Zoom means BookMeet can make the link itself for
// each booking. Where it can't, the admin page shows the choice greyed with the next step
// named by Needs, so nobody picks something that then fails (spec E4). A link the owner
// pastes belongs under "Video link"; a meeting type already saved with a pasted link
// keeps it, because validateLocation runs only when the location changes.
type LocationOption struct {
	Type  string `json:"type"`
	Works bool   `json:"works"`
	// Needs says what is missing when Works is false: "connect_google",
	// "connect_microsoft", "connect_zoom", or "not_available" (nothing the person can do
	// here: no Zoom app, or the `zoom` flag is off for this person).
	Needs string `json:"needs,omitempty"`
}

// locationOptions lists the locations offered on a meeting type, in the order the page
// shows them: Google Meet first, then the other links BookMeet can make, then the ones
// that need nothing connected. BookMeet's own video is not in the list (built_in_video.go).
//
// The first three must agree with validateLocation for an empty link: an option that
// Works here is one validateLocation accepts with nothing typed in.
// TestLocationOptions_agreeWithWhatSavingAccepts holds that.
func (h *Handler) locationOptions(ctx context.Context, ownerID string) []LocationOption {
	meet := LocationOption{Type: "google_meet", Needs: "connect_google"}
	teams := LocationOption{Type: "teams", Needs: "connect_microsoft"}
	if cal := h.getCal(); cal != nil {
		if ok, err := cal.CanAutoGenerate(ctx, ownerID, "google_meet"); err == nil && ok {
			meet.Works, meet.Needs = true, ""
		}
		if ok, err := cal.CanAutoGenerate(ctx, ownerID, "teams"); err == nil && ok {
			teams.Works, teams.Needs = true, ""
		}
	}
	zoom := LocationOption{Type: "zoom", Needs: "not_available"}
	if zc := h.zoomFor(ctx, ownerID); zc != nil {
		zoom.Needs = "connect_zoom"
		if ok, err := zc.Connected(ctx, ownerID); err == nil && ok {
			zoom.Works, zoom.Needs = true, ""
		}
	}
	return []LocationOption{
		meet, zoom, teams,
		{Type: "phone", Works: true},
		{Type: "link", Works: true},
		{Type: "in_person", Works: true},
	}
}
