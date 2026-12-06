package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/calendar"
	"github.com/calnode/calnode/internal/featureflag"
	"github.com/calnode/calnode/internal/uid"
	"github.com/calnode/calnode/internal/zoom"
)

type locOption struct {
	Type  string `json:"type"`
	Works bool   `json:"works"`
	Needs string `json:"needs"`
}

// locOptions reads a meeting type as the admin and returns its location list in order.
func locOptions(t *testing.T, ws adminWorkspace) []locOption {
	t.Helper()
	rec := etCall(t, ws.h.RequireAuth(ws.h.GetEventType), http.MethodGet, "/v1/event-types/"+ws.slug, ws.slug, "", ws.memberKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("get event type: %d - %s", rec.Code, rec.Body.String())
	}
	var out struct {
		LocationOptions []locOption `json:"location_options"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.LocationOptions) == 0 {
		t.Fatalf("no location_options on the meeting type: %s", rec.Body.String())
	}
	return out.LocationOptions
}

func optionFor(t *testing.T, opts []locOption, typ string) locOption {
	t.Helper()
	for _, o := range opts {
		if o.Type == typ {
			return o
		}
	}
	t.Fatalf("%s is not in the location list %v", typ, opts)
	return locOption{}
}

// TestLocationOptions_agreeWithWhatSavingAccepts is spec E4: the location list says which
// choices can work for the meeting type's owner, and it never says "works" about one the
// server would then refuse to save, or "can't" about one it would accept.
//
// It is asked as an admin about a member's meeting type throughout, so it also holds that
// the answer is about the OWNER's connections, not the reader's.
func TestLocationOptions_agreeWithWhatSavingAccepts(t *testing.T) {
	ws := setupAdminWorkspace(t)
	ws.h.SetCalendar(calendar.NewService(ws.db))

	check := func(when string, want map[string]locOption) {
		t.Helper()
		opts := locOptions(t, ws)
		if opts[0].Type != "google_meet" {
			t.Errorf("%s: the list starts with %q; Google Meet goes first", when, opts[0].Type)
		}
		for _, typ := range []string{"phone", "link", "in_person"} {
			if o := optionFor(t, opts, typ); !o.Works {
				t.Errorf("%s: %s is marked as not working; it needs nothing connected", when, typ)
			}
		}
		for _, o := range opts {
			if o.Type == "livekit" {
				t.Errorf("%s: BookMeet's own video is in the list; it is not offered", when)
			}
		}
		for typ, w := range want {
			got := optionFor(t, opts, typ)
			if got.Works != w.Works || got.Needs != w.Needs {
				t.Errorf("%s: %s = works %v, needs %q; want works %v, needs %q", when, typ, got.Works, got.Needs, w.Works, w.Needs)
			}
			// Saving it with nothing typed in must be accepted exactly when it "works".
			rec := etCall(t, ws.h.RequireAuth(ws.h.PatchEventType), http.MethodPatch, "/v1/event-types/"+ws.slug, ws.slug,
				`{"location_type":"`+typ+`","location_value":""}`, ws.memberKey)
			if saved := rec.Code == http.StatusOK; saved != got.Works {
				t.Errorf("%s: the list says %s works=%v but saving it answered %d - %s", when, typ, got.Works, rec.Code, rec.Body.String())
			}
			// Back to a location that is always valid, so the next save is a change again.
			if rec := etCall(t, ws.h.RequireAuth(ws.h.PatchEventType), http.MethodPatch, "/v1/event-types/"+ws.slug, ws.slug,
				`{"location_type":"in_person","location_value":""}`, ws.memberKey); rec.Code != http.StatusOK {
				t.Fatalf("reset to in person: %d - %s", rec.Code, rec.Body.String())
			}
		}
	}

	check("nothing connected, no Zoom app", map[string]locOption{
		"google_meet": {Needs: "connect_google"},
		"teams":       {Needs: "connect_microsoft"},
		"zoom":        {Needs: "not_available"},
	})

	zc, err := zoom.New(ws.db, "client", "secret", "http://localhost/zoom/callback", strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	ws.h.SetZoom(zc)
	// Spec E3: Zoom is behind the `zoom` flag. With the flag off for the owner, a Zoom app
	// on the server changes nothing for them, even with the owner connected.
	if _, err := ws.db.Exec(`INSERT INTO zoom_connections (user_id, access_token_enc) VALUES (?, 'x')`, ws.memberID); err != nil {
		t.Fatal(err)
	}
	check("a Zoom app, the owner's zoom flag off", map[string]locOption{
		"zoom": {Needs: "not_available"},
	})
	if _, err := ws.db.Exec(`DELETE FROM zoom_connections WHERE user_id = ?`, ws.memberID); err != nil {
		t.Fatal(err)
	}
	ws.h.SetFlagForTest(t, featureflag.Zoom, ws.memberID, true)
	// The admin who is reading has Zoom and a Google Calendar; the owner has neither.
	if _, err := ws.db.Exec(`INSERT INTO zoom_connections (user_id, access_token_enc) VALUES (?, 'x')`, ws.adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.db.Exec(`INSERT INTO calendar_connections (id,user_id,provider,access_token_enc,calendar_id,is_destination) VALUES ('c-admin',?,'google','test','primary',1)`, ws.adminID); err != nil {
		t.Fatal(err)
	}
	check("only the reader is connected", map[string]locOption{
		"google_meet": {Needs: "connect_google"},
		"zoom":        {Needs: "connect_zoom"},
	})

	if _, err := ws.db.Exec(`INSERT INTO zoom_connections (user_id, access_token_enc) VALUES (?, 'x')`, ws.memberID); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.db.Exec(`INSERT INTO calendar_connections (id,user_id,provider,access_token_enc,calendar_id,is_destination) VALUES ('c-member',?,'google','test','primary',1)`, ws.memberID); err != nil {
		t.Fatal(err)
	}
	check("the owner has Zoom and a Google Calendar", map[string]locOption{
		"google_meet": {Works: true},
		"zoom":        {Works: true},
		"teams":       {Needs: "connect_microsoft"},
	})

	// And a new meeting type of theirs starts on Google Meet, ahead of Zoom.
	created := createEventType(t, ws.h, ws.memberKey, `{"slug":"new-`+uid.New()[:8]+`","name":"New","duration_minutes":30}`)
	if got, _ := created["location_type"].(string); got != "google_meet" {
		t.Errorf("a new meeting type for someone with Google Calendar and Zoom starts on %q; want google_meet", got)
	}
}
