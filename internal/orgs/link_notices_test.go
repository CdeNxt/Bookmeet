package orgs

import "testing"

// The two link-notice switches (spec step 4) live beside the seven booking email switches
// and change none of them; changing those leaves the link switches alone.
func TestLinkNotices_switchesStandApartFromTheSevenEmailSwitches(t *testing.T) {
	w := newWorld(t)
	two := w.tenants[2]
	seven := []string{"notify_confirmation", "notify_cancellation", "notify_reschedule", "notify_reminder",
		"notify_host_booking", "notify_host_cancel", "notify_host_reschedule"}

	me := w.call(two, "GET", "/v1/users/me", nil)
	if me["notify_link_empty"] != true || me["notify_link_ran_out"] != false {
		t.Fatalf("defaults: no times left %v, ran out %v; want on, off", me["notify_link_empty"], me["notify_link_ran_out"])
	}
	before := map[string]any{}
	for _, k := range seven {
		before[k] = me[k]
	}

	got := w.call(two, "PATCH", "/v1/users/me", map[string]any{"notify_link_empty": false, "notify_link_ran_out": true})
	for _, k := range seven {
		if got[k] != before[k] {
			t.Errorf("%s changed from %v to %v when only link notices were set", k, before[k], got[k])
		}
	}
	if got["notify_link_empty"] != false || got["notify_link_ran_out"] != true {
		t.Errorf("link switches not saved: %v %v", got["notify_link_empty"], got["notify_link_ran_out"])
	}

	got = w.call(two, "PATCH", "/v1/users/me", map[string]any{"notify_reminder": false, "notify_host_cancel": false})
	if got["notify_reminder"] != false || got["notify_host_cancel"] != false {
		t.Errorf("an email switch did not save: %v %v", got["notify_reminder"], got["notify_host_cancel"])
	}
	again := w.call(two, "GET", "/v1/users/me", nil)
	if again["notify_link_empty"] != false || again["notify_link_ran_out"] != true {
		t.Errorf("changing email switches moved the link switches: %v %v", again["notify_link_empty"], again["notify_link_ran_out"])
	}
}
