package connstore

import (
	"context"
	"errors"
	"testing"
)

// The plan's limit on calendar accounts (SPEC-settings-entitlements, step 1). Every
// provider's save calls ResolveFlags, so this is the gate for Google, Microsoft and CalDAV.
func TestResolveFlags_planLimit(t *testing.T) {
	database := newTestDB(t)
	seedUser(t, database, "u1")
	seedUser(t, database, "u2")
	seedConnection(t, database, "u1", "google", "a@example.com", 1, 1)
	limited := WithLimit(context.Background(), 1)

	// Reconnecting the same account is not a second one.
	if _, _, existing, err := ResolveFlags(limited, database, "u1", "google", "a@example.com"); err != nil || !existing {
		t.Errorf("same account again = existing %t, %v; want existing and no error", existing, err)
	}
	// A new account at the limit is refused, whichever provider and whoever in the account.
	for _, c := range []struct{ user, provider, email string }{
		{"u1", "google", "b@example.com"},
		{"u1", "microsoft", "a@example.com"},
		{"u1", "caldav", "c@icloud.com"},
		{"u2", "google", "d@example.com"},
	} {
		if _, _, _, err := ResolveFlags(limited, database, c.user, c.provider, c.email); !errors.Is(err, ErrLimit) {
			t.Errorf("%s %s %s at the limit = %v; want ErrLimit", c.user, c.provider, c.email, err)
		}
	}
	// No limit in the context (a token refresh), or 0: never refused.
	for name, ctx := range map[string]context.Context{"none": context.Background(), "zero": WithLimit(context.Background(), 0)} {
		if _, _, _, err := ResolveFlags(ctx, database, "u1", "google", "b@example.com"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Below the limit: allowed.
	if _, _, _, err := ResolveFlags(WithLimit(context.Background(), 2), database, "u1", "google", "b@example.com"); err != nil {
		t.Errorf("below the limit: %v", err)
	}
}
