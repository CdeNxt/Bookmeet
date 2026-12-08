// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.

package handler

import (
	"context"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/featureflag"
)

// SetCalendarCheckTimeout overrides the booking-time free/busy deadline for a test and
// returns the restore func.
func SetCalendarCheckTimeout(d time.Duration) (restore func()) {
	orig := calendarCheckTimeout
	calendarCheckTimeout = d
	return func() { calendarCheckTimeout = orig }
}

// SetFlagForTest switches a feature flag on or off for one person, as the owner would.
func (h *Handler) SetFlagForTest(t *testing.T, k featureflag.Key, userID string, on bool) {
	t.Helper()
	st := featureflag.Off
	if on {
		st = featureflag.On
	}
	if err := h.flags.Set(context.Background(), k, userID, st, "test"); err != nil {
		t.Fatalf("set %s: %v", k, err)
	}
}
