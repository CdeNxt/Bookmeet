package featureflag_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/featureflag"
)

const (
	owner  = "u-owner"
	friend = "u-friend"
	other  = "u-other"
)

func newStore(t *testing.T) (*featureflag.Store, *sql.DB) {
	t.Helper()
	database, err := db.Open("sqlite://:memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	if err := db.Migrate(database); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	for _, q := range []string{
		`INSERT INTO users (id, email, name, is_owner, is_admin) VALUES ('` + owner + `', 'owner@example.com', 'Owner', 1, 1)`,
		`INSERT INTO users (id, email, name) VALUES ('` + friend + `', 'friend@example.com', 'Friend')`,
		`INSERT INTO users (id, email, name) VALUES ('` + other + `', 'other@example.com', 'Other')`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return featureflag.New(database, nil), database
}

func TestDefaults_ownerGetsEveryFlag_othersTheFlagsDefault(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	for _, d := range featureflag.All() {
		// The owner gets every flag early, except one marked OffForOwner: a feature that
		// cannot work until something outside BookMeet is set up.
		if got := s.Enabled(ctx, owner, d.Key); got == d.OffForOwner {
			t.Errorf("%s: %v for the owner, want %v", d.Key, got, !d.OffForOwner)
		}
		if got := s.Enabled(ctx, friend, d.Key); got != d.Default {
			t.Errorf("%s: %v for a member, want the default %v", d.Key, got, d.Default)
		}
	}
	// Exactly one flag is held back from the owner; switching it on for them works.
	for _, d := range featureflag.All() {
		if d.OffForOwner != (d.Key == featureflag.SendFromGmail) {
			t.Errorf("%s: OffForOwner = %v; only sending from Gmail is held back", d.Key, d.OffForOwner)
		}
	}
	if err := s.Set(ctx, featureflag.SendFromGmail, owner, featureflag.On, owner); err != nil || !s.Enabled(ctx, owner, featureflag.SendFromGmail) {
		t.Errorf("switching it on for the owner did not take: %v", err)
	}
	if !s.Enabled(ctx, friend, featureflag.AgentAssistant) {
		t.Error("the assistant in the person's own AI app must start on for everyone")
	}
	if s.Enabled(ctx, friend, featureflag.Telegram) {
		t.Error("Telegram must start off for everyone but the owner")
	}
}

func TestPersonSwitch_changesOnlyThatPerson(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	if err := s.Set(ctx, featureflag.Telegram, friend, featureflag.On, owner); err != nil {
		t.Fatal(err)
	}
	if !s.Enabled(ctx, friend, featureflag.Telegram) {
		t.Error("switched on for the friend, still off")
	}
	if s.Enabled(ctx, other, featureflag.Telegram) {
		t.Error("switching it on for one person turned it on for another")
	}

	if err := s.Set(ctx, featureflag.AgentAssistant, friend, featureflag.Off, owner); err != nil {
		t.Fatal(err)
	}
	if s.Enabled(ctx, friend, featureflag.AgentAssistant) {
		t.Error("switched off for the friend, still on")
	}
	if !s.Enabled(ctx, other, featureflag.AgentAssistant) {
		t.Error("switching it off for one person turned it off for another")
	}

	// Clearing the switch goes back to the default.
	if err := s.Set(ctx, featureflag.AgentAssistant, friend, "", owner); err != nil {
		t.Fatal(err)
	}
	// Exactly one flag is held back from the owner; switching it on for them works.
	for _, d := range featureflag.All() {
		if d.OffForOwner != (d.Key == featureflag.SendFromGmail) {
			t.Errorf("%s: OffForOwner = %v; only sending from Gmail is held back", d.Key, d.OffForOwner)
		}
	}
	if err := s.Set(ctx, featureflag.SendFromGmail, owner, featureflag.On, owner); err != nil || !s.Enabled(ctx, owner, featureflag.SendFromGmail) {
		t.Errorf("switching it on for the owner did not take: %v", err)
	}
	if !s.Enabled(ctx, friend, featureflag.AgentAssistant) {
		t.Error("cleared switch did not return to the default")
	}
}

func TestOrder_personBeatsEveryone_killSwitchBeatsAll(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Set(ctx, featureflag.BookByChat, "", featureflag.On, owner))
	if !s.Enabled(ctx, other, featureflag.BookByChat) {
		t.Error("on for everyone, off for a member")
	}
	must(s.Set(ctx, featureflag.BookByChat, friend, featureflag.Off, owner))
	if s.Enabled(ctx, friend, featureflag.BookByChat) {
		t.Error("a person's own off must beat on for everyone")
	}
	must(s.Set(ctx, featureflag.BookByChat, "", featureflag.Off, owner))
	if s.Enabled(ctx, owner, featureflag.BookByChat) {
		t.Error("off for everyone must beat the owner's default")
	}
	must(s.Set(ctx, featureflag.BookByChat, owner, featureflag.On, owner))
	if !s.Enabled(ctx, owner, featureflag.BookByChat) {
		t.Error("a person's own on must beat off for everyone")
	}
	must(s.Set(ctx, featureflag.BookByChat, "", featureflag.ForcedOff, owner))
	if s.Enabled(ctx, owner, featureflag.BookByChat) {
		t.Error("the kill switch must beat a person's own on")
	}
}

func TestSet_refusesWhatIsNotAFlagOrAState(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	for name, err := range map[string]error{
		"unknown flag":          s.Set(ctx, "no_such_flag", friend, featureflag.On, owner),
		"unknown state":         s.Set(ctx, featureflag.Telegram, friend, "maybe", owner),
		"kill switch on person": s.Set(ctx, featureflag.Telegram, friend, featureflag.ForcedOff, owner),
	} {
		if !errors.Is(err, featureflag.ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
	if s.Enabled(ctx, owner, "no_such_flag") {
		t.Error("an unknown flag must read as off")
	}
}

func TestUnreadableSwitches_readAsOff(t *testing.T) {
	s, database := newStore(t)
	ctx := context.Background()
	if _, err := database.Exec(`DROP TABLE feature_flag_overrides`); err != nil {
		t.Fatal(err)
	}
	for _, d := range featureflag.All() {
		if s.Enabled(ctx, owner, d.Key) {
			t.Errorf("%s: on with no readable switches, want off", d.Key)
		}
	}
}

func TestRemovedPerson_takesTheirSwitchesWithThem(t *testing.T) {
	s, database := newStore(t)
	ctx := context.Background()
	if err := s.Set(ctx, featureflag.Telegram, friend, featureflag.On, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`DELETE FROM users WHERE id = ?`, friend); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM feature_flag_overrides WHERE user_id = ?`, friend).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d switches left for a removed person, want 0", n)
	}
}
