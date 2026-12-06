package handler

import (
	"strings"
	"testing"
	"time"
)

// A stored value the page does not understand can never empty the list.
func TestBookingsViewOf(t *testing.T) {
	for stored, want := range map[string]string{
		"":                        "upcoming",
		"past":                    "past",
		"cancelled,upcoming":      "upcoming,cancelled",
		"upcoming,past,cancelled": "upcoming,past,cancelled",
		"nonsense":                "upcoming",
		" past , nonsense":        "past",
		"past,past":               "past",
	} {
		if got := strings.Join(bookingsViewOf(stored), ","); got != want {
			t.Errorf("bookingsViewOf(%q) = %q; want %q", stored, got, want)
		}
	}
}

// The named ranges are whole days in the person's own time zone, and "this week" starts on
// their own first day of the week.
func TestBookingsDateRange(t *testing.T) {
	// Wednesday 9 December 2026, 23:30 in Auckland; still the morning of the 9th in UTC.
	akl, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 9, 23, 30, 0, 0, akl).UTC()
	day := func(loc *time.Location, d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, loc) }

	for _, c := range []struct {
		name     string
		user     AuthUser
		from, to time.Time
	}{
		{"this_week", AuthUser{IANATZ: "Pacific/Auckland", WeekStart: 1}, day(akl, 7), day(akl, 14)},
		{"this_week", AuthUser{IANATZ: "Pacific/Auckland", WeekStart: 0}, day(akl, 6), day(akl, 13)},
		{"next_7_days", AuthUser{IANATZ: "Pacific/Auckland"}, day(akl, 9), day(akl, 16)},
		{"last_30_days", AuthUser{IANATZ: "Pacific/Auckland"}, day(akl, 9).AddDate(0, 0, -29), day(akl, 10)},
		// No time zone on the row, or one that does not exist: UTC rather than an error.
		{"next_7_days", AuthUser{}, day(time.UTC, 9), day(time.UTC, 16)},
		{"next_7_days", AuthUser{IANATZ: "Not/AZone"}, day(time.UTC, 9), day(time.UTC, 16)},
	} {
		from, to, err := bookingsDateRange(c.name, "", "", c.user, now)
		if err != nil || !from.Equal(c.from) || !to.Equal(c.to) {
			t.Errorf("%s for %+v: %s to %s (%v); want %s to %s", c.name, c.user.IANATZ, from, to, err, c.from, c.to)
		}
	}

	// Sunday: with Monday as the first day, the week began six days ago.
	sunday := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	if from, to, _ := bookingsDateRange("this_week", "", "", AuthUser{IANATZ: "UTC", WeekStart: 1}, sunday); !from.Equal(day(time.UTC, 7)) || !to.Equal(day(time.UTC, 14)) {
		t.Errorf("this week on a Sunday, weeks starting Monday: %s to %s; want the 7th to the 14th", from, to)
	}

	// Picked dates: both days are included; either may be left out.
	u := AuthUser{IANATZ: "Pacific/Auckland"}
	if from, to, err := bookingsDateRange("custom", "2026-12-07", "2026-12-07", u, now); err != nil || !from.Equal(day(akl, 7)) || !to.Equal(day(akl, 8)) {
		t.Errorf("one picked day: %s to %s (%v); want the whole of the 7th", from, to, err)
	}
	if from, to, err := bookingsDateRange("custom", "", "", u, now); err != nil || !from.IsZero() || !to.IsZero() {
		t.Errorf("no days picked: %s to %s (%v); want no bounds", from, to, err)
	}
	for _, bad := range [][3]string{{"custom", "7 Dec", ""}, {"custom", "", "2026-13-01"}, {"custom", "2026-12-09", "2026-12-07"}, {"sometime", "", ""}, {"", "", ""}} {
		if _, _, err := bookingsDateRange(bad[0], bad[1], bad[2], u, now); err == nil {
			t.Errorf("range %v was accepted; want an error", bad)
		}
	}
}
