package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// A meeting type kept off the public booking page ("Shown on my public booking page" off)
// can still be offered to one guest on a personal link, when the owner names it. It stays
// out of a link where the guest picks from all the owner's types.
func TestHiddenType_canBeOfferedOnAPersonalLink(t *testing.T) {
	f := newOwnerFixture(t)
	if rec := f.createEventType(t, "vip", "calendar"); rec.Code != http.StatusCreated {
		t.Fatalf("create event type: %d", rec.Code)
	}
	if _, err := f.h.db.Exec(`UPDATE event_types SET name = 'VIP session', is_public = 0 WHERE slug = 'vip'`); err != nil {
		t.Fatal(err)
	}
	cs := connectCardApp(t, f.h)
	windows := []map[string]any{{"date": date(2), "start": "10:00", "end": "12:00"}}

	// The card's picker lists it, marked.
	var types cardMeetingTypesOut
	structured(t, callRaw(t, cs, "card_meeting_types", map[string]any{}), &types)
	marked := false
	for _, ty := range types.Types {
		if ty.Slug == "vip" {
			marked = ty.Hidden
		} else if ty.Hidden {
			t.Errorf("%s is marked hidden", ty.Slug)
		}
	}
	if !marked {
		t.Fatalf("the hidden type is not in the picker, or not marked: %+v", types.Types)
	}

	// Named, it makes a link for that type alone.
	var made createPersonalLinkOut
	res := callRaw(t, cs, "create_personal_link", map[string]any{"guest_name": "Ann", "event_type": "vip", "windows": windows})
	structured(t, res, &made)
	if res.IsError || made.EventType != "vip" || made.LinkID == "" {
		t.Fatalf("a link for the hidden type: %+v", made)
	}
	l, err := f.h.personalLinks().ByID(context.Background(), made.LinkID)
	if err != nil {
		t.Fatal(err)
	}
	offered, err := f.h.personalLinkTypes(context.Background(), l)
	if err != nil || len(offered) != 1 || offered[0].Slug != "vip" {
		t.Fatalf("what the guest is offered: %+v %v", offered, err)
	}

	// No type named: the guest picks from the types on the public page only.
	var open createPersonalLinkOut
	res = callRaw(t, cs, "create_personal_link", map[string]any{"guest_name": "Bo", "windows": windows})
	structured(t, res, &open)
	if res.IsError || open.LinkID == "" {
		t.Fatalf("a link for any type: %+v", open)
	}
	l, err = f.h.personalLinks().ByID(context.Background(), open.LinkID)
	if err != nil {
		t.Fatal(err)
	}
	offered, err = f.h.personalLinkTypes(context.Background(), l)
	if err != nil || len(offered) == 0 {
		t.Fatalf("any type: %+v %v", offered, err)
	}
	for _, ty := range offered {
		if ty.Slug == "vip" {
			t.Fatalf("the hidden type is offered on a link for any type: %+v", offered)
		}
	}

	// The generic list an agent reads stays the public one, and a refusal names what can be used.
	listed, _ := json.Marshal(callRaw(t, cs, "list_event_types", map[string]any{}))
	if blob := string(listed); strings.Contains(blob, "vip") {
		t.Errorf("list_event_types shows the hidden type: %s", blob)
	}
	if msg := toolError(t, cs, "check_personal_link_offer", map[string]any{"event_type": "nope", "windows": windows}); !strings.Contains(msg, "vip") {
		t.Errorf("the refusal does not name the hidden type: %s", msg)
	}
}
