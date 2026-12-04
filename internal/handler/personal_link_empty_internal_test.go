package handler

import (
	"context"
	"strings"
	"testing"

	"github.com/calnode/calnode/internal/slots"
)

// fillCalendar makes the owner busy for the whole of the fixture link's window.
func (f *chatFixture) fillCalendar() {
	f.cal.mu.Lock()
	f.cal.busy = []slots.Interval{{Start: f.at(16, 0), End: f.at(19, 0)}}
	f.cal.mu.Unlock()
}

func (f *chatFixture) ownerTexts() []string { return f.tg.sent(ownerChat) }

// The New times button opens the old offer in the panel to change. It makes nothing itself.
func TestPersonalLinkSweep_newTimesReopensTheOffer(t *testing.T) {
	f := newChatFixture(t)
	f.fillCalendar()
	f.h.sweepEmptyLinks(context.Background())
	f.tap(t, "New times for Bill")
	if !f.anyText("Here is the old offer") {
		t.Fatalf("the owner was not shown the old offer: %v", f.texts())
	}
	if n := len(f.links(t)); n != 1 {
		t.Errorf("%d links after the tap; want still 1", n)
	}
}

// The sweep notices a link whose times have all gone before a guest does, and says so once.
// A link with times left is left alone.
func TestPersonalLinkSweep_aLinkWhoseTimesRanOutIsToldOnce(t *testing.T) {
	f := newChatFixture(t)
	before := f.ownerMessages()
	f.h.sweepEmptyLinks(context.Background())
	if n := f.ownerMessages(); n != before {
		t.Fatalf("a link with times left drew %d messages", n-before)
	}
	f.fillCalendar()
	f.h.sweepEmptyLinks(context.Background())
	told := f.ownerTexts()
	if len(told) != before+1 || !strings.Contains(told[len(told)-1], "hasn't seen that yet") {
		t.Fatalf("the sweep sent %d messages; last: %v", len(told)-before, told[len(told)-1:])
	}
	f.h.sweepEmptyLinks(context.Background())
	if n := f.ownerMessages(); n != before+1 {
		t.Errorf("a second sweep sent %d more", n-before-1)
	}
}
