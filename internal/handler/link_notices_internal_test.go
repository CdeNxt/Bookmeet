package handler

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Link notices (SPEC-settings-entitlements, step 4): at most one notice per personal link.
// "No times left" is on by default; "ran out" is off by default and never sent after "no
// times left". Each has a switch, and each notice says where to turn it off.

func (f *chatFixture) setNotice(t *testing.T, column string, on bool) {
	t.Helper()
	v := 0
	if on {
		v = 1
	}
	if _, err := f.h.db.Exec(`UPDATE users SET `+column+` = ? WHERE id = ?`, v, f.userID); err != nil {
		t.Fatal(err)
	}
}

// runOut moves the fixture link's expiry an hour into the past, as if it ran out unused.
func (f *chatFixture) runOut(t *testing.T) {
	t.Helper()
	if _, err := f.h.db.Exec(`UPDATE personal_links SET expires_at = ? WHERE id = ?`,
		time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), f.link.ID); err != nil {
		t.Fatal(err)
	}
}

func TestLinkNotices_defaults(t *testing.T) {
	f := newChatFixture(t)
	var empty, ranOut int
	if err := f.h.db.QueryRow(`SELECT notify_link_empty, notify_link_ran_out FROM users WHERE id = ?`, f.userID).Scan(&empty, &ranOut); err != nil {
		t.Fatal(err)
	}
	if empty != 1 || ranOut != 0 {
		t.Errorf("defaults: no times left %d, ran out %d; want on, off", empty, ranOut)
	}
}

// Meredith's case: a link has no times left, and later runs out. One message, naming
// where to turn it off.
func TestLinkNotices_bothConditionsSendOneMessage(t *testing.T) {
	f := newChatFixture(t)
	f.setNotice(t, noticeRanOut, true) // even with both switches on
	before := f.ownerMessages()
	f.fillCalendar()
	f.h.sweepEmptyLinks(context.Background())
	f.runOut(t)
	f.h.sweepRanOut(context.Background())
	f.h.sweepRanOut(context.Background())
	told := f.ownerTexts()
	if len(told) != before+1 {
		t.Fatalf("%d messages for one link; want 1: %v", len(told)-before, told[before:])
	}
	if !strings.Contains(told[len(told)-1], "Settings → Notifications") {
		t.Errorf("the notice does not say where to turn it off: %q", told[len(told)-1])
	}
}

func TestLinkNotices_ranOutOffByDefaultOnWhenSwitched(t *testing.T) {
	f := newChatFixture(t)
	before := f.ownerMessages()
	f.runOut(t)
	f.h.sweepRanOut(context.Background())
	if n := f.ownerMessages(); n != before {
		t.Fatalf("ran out, switch off by default: %d messages", n-before)
	}

	g := newChatFixture(t)
	g.setNotice(t, noticeRanOut, true)
	before = g.ownerMessages()
	g.runOut(t)
	g.h.sweepRanOut(context.Background())
	told := g.ownerTexts()
	if len(told) != before+1 || !strings.Contains(told[len(told)-1], "ran out without a booking") ||
		!strings.Contains(told[len(told)-1], "Settings → Notifications") {
		t.Fatalf("ran out, switch on: %v", told[before:])
	}
}

func TestLinkNotices_noTimesLeftOffSendsNothing(t *testing.T) {
	f := newChatFixture(t)
	f.setNotice(t, noticeEmpty, false)
	before := f.ownerMessages()
	f.fillCalendar()
	f.h.sweepEmptyLinks(context.Background())
	if n := f.ownerMessages(); n != before {
		t.Fatalf("no times left, switched off: %d messages", n-before)
	}
	// Switched back on while still empty: told then, once.
	f.setNotice(t, noticeEmpty, true)
	f.h.sweepEmptyLinks(context.Background())
	f.h.sweepEmptyLinks(context.Background())
	if n := f.ownerMessages(); n != before+1 {
		t.Errorf("switched back on: %d messages; want 1", n-before)
	}
}

// A hosted account's menu has no Settings → AI, and Settings → Assistant only while
// BookMeet's assistant is ready for it, so a notice never names a page it lacks.
func TestLinkNotices_neverNameAPageTheAccountCannotOpen(t *testing.T) {
	f := newChatFixture(t)
	f.h.hostedAccount = true
	if _, err := f.h.db.Exec(`UPDATE server_settings SET assistant_exceptions = 0 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	// The offered day is closed: only an exception would open it.
	if _, err := f.h.db.Exec(`DELETE FROM availability_rules WHERE day_of_week = ?`, int(f.day.Weekday())); err != nil {
		t.Fatal(err)
	}
	before := f.ownerMessages()
	f.h.sweepEmptyLinks(context.Background())
	told := f.ownerTexts()
	if len(told) != before+1 {
		t.Fatalf("%d messages; want 1", len(told)-before)
	}
	pages := []string{"Settings → AI", "Settings > AI", "Feature flags", "Settings → Email"}
	if !f.h.assistantReady(context.Background()) {
		pages = append(pages, "Settings → Assistant")
	}
	for _, page := range pages {
		if strings.Contains(told[len(told)-1], page) {
			t.Errorf("a hosted account was pointed at %q, which its menu does not have: %q", page, told[len(told)-1])
		}
	}
}
