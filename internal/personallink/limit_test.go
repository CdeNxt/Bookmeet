package personallink_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/calnode/calnode/internal/personallink"
)

// The plan's limit on active links (SPEC-settings-entitlements, step 1).

func (e *env) limit(n int) { e.svc.SetLimit(func(context.Context) int { return n }) }

func (e *env) fill(t *testing.T, n int) []*personallink.Link {
	t.Helper()
	var out []*personallink.Link
	for i := 0; i < n; i++ {
		l, _ := e.create(t, fmt.Sprintf("Guest %d", i), win(1, 9, 11))
		out = append(out, l)
	}
	return out
}

func (e *env) tryCreate(name string) error {
	_, _, err := e.svc.Create(context.Background(), personallink.CreateParams{
		UserID: owner, EventTypeID: etOwn, GuestName: name, Windows: []personallink.Window{win(1, 9, 11)},
	})
	return err
}

func TestLimit_theEleventhIsRefusedAndNothingIsMade(t *testing.T) {
	e := newEnv(t)
	e.limit(10)
	e.fill(t, 10)
	if err := e.tryCreate("Eleventh"); !errors.Is(err, personallink.ErrLimit) {
		t.Fatalf("11th = %v; want ErrLimit", err)
	}
	if n, _ := e.svc.CountActive(context.Background()); n != 10 {
		t.Errorf("active = %d; want 10", n)
	}
	var all int
	_ = e.db.QueryRow(`SELECT COUNT(*) FROM personal_links`).Scan(&all)
	if all != 10 {
		t.Errorf("links stored = %d; want 10", all)
	}
}

func TestLimit_zeroOrNoneIsNoLimit(t *testing.T) {
	e := newEnv(t)
	e.fill(t, 12) // no limit set
	e.limit(0)
	if err := e.tryCreate("Thirteenth"); err != nil {
		t.Fatalf("limit 0: %v", err)
	}
}

// Every person of the account counts toward the one limit.
func TestLimit_isForTheWholeAccount(t *testing.T) {
	e := newEnv(t)
	e.limit(2)
	e.fill(t, 1)
	if _, _, err := e.svc.Create(context.Background(), personallink.CreateParams{
		UserID: other, EventTypeID: "et-other", GuestName: "Theirs", Windows: []personallink.Window{win(1, 9, 11)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.tryCreate("Third"); !errors.Is(err, personallink.ErrLimit) {
		t.Fatalf("third across two people = %v; want ErrLimit", err)
	}
}

// Booked, cancelled, replaced and run-out links do not count; one waiting on the owner's
// answer, or held by a booking in progress, does.
func TestLimit_countsOnlyWhatIsActive(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ls := e.fill(t, 6)
	if err := e.svc.Claim(ctx, ls[0].ID); err != nil { // claiming: counts
		t.Fatal(err)
	}
	if err := e.svc.SetStatus(ctx, ls[1].ID, personallink.StatusProposed); err != nil { // counts
		t.Fatal(err)
	}
	if err := e.svc.Claim(ctx, ls[2].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO bookings (id, event_type_id, host_id, start_at, end_at, status)
		VALUES ('booking-1', ?, ?, ?, ?, 'confirmed')`, etOwn, owner, at(1, 9).Format(time.RFC3339), at(1, 9).Add(30*time.Minute).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.MarkBooked(ctx, ls[2].ID, "booking-1"); err != nil { // booked: does not
		t.Fatal(err)
	}
	if err := e.svc.Cancel(ctx, owner, ls[3].ID); err != nil { // cancelled: does not
		t.Fatal(err)
	}
	if _, _, err := e.svc.Replace(ctx, owner, ls[4].ID, personallink.CreateParams{ // swap: one out, one in
		EventTypeID: etOwn, GuestName: "Guest 4", Windows: []personallink.Window{win(2, 9, 11)},
	}); err != nil {
		t.Fatal(err)
	}
	// ls[5]: runs out when "now" passes its window, without anyone reading it.
	n, _ := e.svc.CountActive(ctx)
	if n != 4 { // claimed, proposed, the replacement, ls[5]
		t.Fatalf("active = %d; want 4", n)
	}
	e.now = at(1, 12) // after ls[5]'s window; the replacement (Wednesday) is still open
	n, _ = e.svc.CountActive(ctx)
	if n != 3 {
		t.Errorf("active after ls[5] ran out = %d; want 3 (claimed, proposed, replacement)", n)
	}
}

// Two at once with one place left: one is made, one is refused.
func TestLimit_twoAtOnceForTheLastPlace(t *testing.T) {
	e := newEnv(t)
	e.limit(10)
	e.fill(t, 9)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = e.tryCreate(fmt.Sprintf("Racer %d", i))
		}(i)
	}
	wg.Wait()
	made, refused := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			made++
		case errors.Is(err, personallink.ErrLimit):
			refused++
		default:
			t.Errorf("unexpected: %v", err)
		}
	}
	if made != 1 || refused != 1 {
		t.Errorf("made %d, refused %d; want 1 and 1", made, refused)
	}
	if n, _ := e.svc.CountActive(context.Background()); n != 10 {
		t.Errorf("active = %d; want 10", n)
	}
}

// At the limit, a link can still be replaced or given new times: that is not one more.
func TestLimit_replacingOrChangingAtTheLimitWorks(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.limit(10)
	ls := e.fill(t, 10)
	if _, _, err := e.svc.Replace(ctx, owner, ls[0].ID, personallink.CreateParams{
		EventTypeID: etOwn, GuestName: "Guest 0", Windows: []personallink.Window{win(2, 9, 11)},
	}); err != nil {
		t.Fatalf("replace at the limit: %v", err)
	}
	if _, err := e.svc.Change(ctx, owner, ls[1].ID, personallink.CreateParams{
		EventTypeID: etOwn, GuestName: "Guest 1", Windows: []personallink.Window{win(3, 9, 11)},
	}); err != nil {
		t.Fatalf("change at the limit: %v", err)
	}
}

// New times on a link that ran out open it again: refused at the limit, allowed below it.
func TestLimit_reopeningARunOutLinkCounts(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.limit(2)
	old, _ := e.create(t, "Old", win(0, 9, 10)) // Monday
	e.now = at(0, 11)                           // Old has run out
	e.fill(t, 2)                                // two active, Tuesday
	again := personallink.CreateParams{EventTypeID: etOwn, GuestName: "Old", Windows: []personallink.Window{win(2, 9, 11)}}
	if _, err := e.svc.Change(ctx, owner, old.ID, again); !errors.Is(err, personallink.ErrLimit) {
		t.Fatalf("reopen at the limit = %v; want ErrLimit", err)
	}
	if got := e.status(t, old.ID); got != personallink.StatusExpired {
		t.Errorf("refused link status = %q; want it left as it was (expired)", got)
	}
	e.limit(3)
	if _, err := e.svc.Change(ctx, owner, old.ID, again); err != nil {
		t.Fatalf("reopen below the limit: %v", err)
	}
}

// Replacing a link that ran out is one more as well: the old one no longer counted.
func TestLimit_replacingARunOutLinkCounts(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.limit(2)
	old, _ := e.create(t, "Old", win(0, 9, 10))
	e.now = at(0, 11)
	e.fill(t, 2)
	if _, _, err := e.svc.Replace(ctx, owner, old.ID, personallink.CreateParams{
		EventTypeID: etOwn, GuestName: "Old", Windows: []personallink.Window{win(2, 9, 11)},
	}); !errors.Is(err, personallink.ErrLimit) {
		t.Fatalf("replace a run-out link at the limit = %v; want ErrLimit", err)
	}
	if got := e.status(t, old.ID); got != personallink.StatusExpired {
		t.Errorf("old link = %q; want it left as it was (the refusal rolled back)", got)
	}
}

// Over the limit (the plan went down): nothing is taken away, and each link still works.
func TestLimit_overTheLimitKeepsEverything(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ls := e.fill(t, 12)
	e.limit(10)
	if err := e.tryCreate("One more"); !errors.Is(err, personallink.ErrLimit) {
		t.Fatalf("over the limit = %v; want ErrLimit", err)
	}
	for _, l := range ls {
		if got := e.status(t, l.ID); got != personallink.StatusOpen {
			t.Errorf("%s = %q; want open", l.GuestName, got)
		}
	}
	if err := e.svc.Claim(ctx, ls[11].ID); err != nil { // a guest can still book the 12th
		t.Fatalf("claim over the limit: %v", err)
	}
}
