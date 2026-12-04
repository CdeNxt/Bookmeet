package handler

import (
	"context"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/booking"
	"github.com/calnode/calnode/internal/personallink"
)

const guestZone = "America/Los_Angeles"

// chatFixture is an owner with the assistant on and one personal link for Bill, offering
// 17:00-18:30 UTC three days out. For a guest in Los Angeles that is a morning. (The name
// is from the guest chat page, parked in 1.28: docs/parked/live-chat.md.)
type chatFixture struct {
	*ownerFixture
	link  *personallink.Link
	token string
	day   time.Time // midnight UTC of the offered day
}

func newChatFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := &chatFixture{ownerFixture: newOwnerFixture(t)}
	f.day, _ = time.Parse("2006-01-02", date(3))
	var err error
	f.link, f.token, err = f.h.personalLinks().Create(context.Background(), personallink.CreateParams{
		UserID: f.userID, EventTypeID: f.etID, GuestName: "Bill Mathers", Topic: "the contract",
		Windows: []personallink.Window{{Start: f.day.Add(17 * time.Hour), End: f.day.Add(18*time.Hour + 30*time.Minute)}},
	})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	return f
}

// at is hour:minute UTC on the offered day.
func (f *chatFixture) at(hour, minute int) time.Time {
	return f.day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

func (f *chatFixture) reload(t *testing.T) *personallink.Link {
	t.Helper()
	l, err := f.h.personalLinks().Get(context.Background(), f.userID, f.link.ID)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func (f *chatFixture) ownerMessages() int { return len(f.tg.sent(ownerChat)) }

func (f *chatFixture) guestAttendee() booking.Attendee {
	return booking.Attendee{Name: "Bill Mathers", Email: "bill@example.com", IANATimezone: guestZone}
}
