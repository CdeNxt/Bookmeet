package booking

import (
	"testing"
	"time"
)

// Every status lands in exactly one group. The bookings table holds 'confirmed' and
// 'cancelled' today; 'rescheduled' is a status the list filter accepts; the rest are words
// this code does not know, which must still be listed somewhere rather than vanish.
func TestGroupOf_everyStatusIsInExactlyOneGroup(t *testing.T) {
	now := time.Date(2031, 1, 15, 12, 0, 0, 0, time.UTC)
	ended := now.Add(-time.Minute)
	underWay := now.Add(10 * time.Minute)
	later := now.Add(48 * time.Hour)

	for _, c := range []struct {
		status string
		endAt  time.Time
		want   string
	}{
		{"confirmed", later, GroupUpcoming},
		{"confirmed", underWay, GroupUpcoming}, // begun, not finished: still upcoming
		{"confirmed", now, GroupUpcoming},      // ends this second
		{"confirmed", ended, GroupPast},
		{"cancelled", later, GroupCancelled},
		{"cancelled", ended, GroupCancelled}, // cancelled stays cancelled once its time passes
		{"rescheduled", later, GroupUpcoming},
		{"rescheduled", ended, GroupPast},
		{"pending", later, GroupUpcoming},
		{"pending", ended, GroupPast},
		{"no_show", ended, GroupPast},
		{"no_show", later, GroupUpcoming},
		{"completed", ended, GroupPast},
		{"completed", later, GroupUpcoming},
		{"something new", later, GroupUpcoming},
		{"something new", ended, GroupPast},
		{"", later, GroupUpcoming},
		{"", ended, GroupPast},
	} {
		got := GroupOf(c.status, c.endAt, now)
		if got != c.want {
			t.Errorf("GroupOf(%q, ends %s) = %q; want %q", c.status, c.endAt.Sub(now), got, c.want)
		}
		known := 0
		for _, g := range Groups {
			if g == got {
				known++
			}
		}
		if known != 1 {
			t.Errorf("GroupOf(%q) = %q, which is not one of the page's groups %v", c.status, got, Groups)
		}
	}
	if len(Groups) != 3 || Groups[0] != GroupUpcoming || Groups[1] != GroupPast || Groups[2] != GroupCancelled {
		t.Errorf("Groups = %v; want upcoming, past, cancelled", Groups)
	}
}

// The condition SQLite is given for a group exists for every group and only for those.
func TestGroupSQL_knowsEveryGroup(t *testing.T) {
	for _, g := range Groups {
		if _, _, ok := groupSQL(g); !ok {
			t.Errorf("groupSQL(%q) is not known", g)
		}
	}
	if _, _, ok := groupSQL("everything"); ok {
		t.Error("groupSQL knows a group the page does not have")
	}
}

func TestLikePattern_wildcardsAreLiteral(t *testing.T) {
	for in, want := range map[string]string{
		"bill":   `%bill%`,
		"50%":    `%50\%%`,
		"a_b":    `%a\_b%`,
		`a\b`:    `%a\\b%`,
		"":       `%%`,
		"O'Neil": `%O'Neil%`,
	} {
		if got := likePattern(in); got != want {
			t.Errorf("likePattern(%q) = %q; want %q", in, got, want)
		}
	}
}
