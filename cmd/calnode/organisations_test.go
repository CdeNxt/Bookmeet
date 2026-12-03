package main

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/keyvault"
	"github.com/calnode/calnode/internal/orgs"
)

// rotate-key and recover-key reach every organisation, because one platform secret wraps
// all of their data keys.
func TestEveryDatabaseReachesEveryOrganisation(t *testing.T) {
	const old, next = "platform-secret-for-this-test-0001", "platform-secret-for-this-test-0002"
	dir := t.TempDir()
	t.Setenv("DATABASE_URL", "sqlite://"+filepath.Join(dir, "calnode.db"))
	t.Setenv("DATA_DIR", dir)
	ctx := context.Background()
	cfg := config.Load()

	first, err := db.Open(cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := db.Migrate(first); err != nil {
		t.Fatal(err)
	}
	if _, err := keyvault.Open(first, old, "", true); err != nil {
		t.Fatal(err)
	}
	central, err := orgs.OpenCentral(ctx, layout(cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer central.Close()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := orgs.Create(ctx, central, cfg, orgs.Secrets{Platform: old}, "Second",
		orgs.Owner{Name: "Ada", Email: "ada@example.com", Password: "correct-horse-battery-1"}, quiet); err != nil {
		t.Fatal(err)
	}

	var seen []string
	rotate := func() error {
		seen = nil
		return everyDatabase(func(name string, database *sql.DB) error {
			seen = append(seen, name)
			if err := keyvault.RotatePrimary(database, old, next); err != nil {
				return keyvault.RotatePrimary(database, next, next) // already done
			}
			return nil
		})
	}
	for run := 1; run <= 2; run++ { // a second run changes nothing and succeeds
		if err := rotate(); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if len(seen) != 2 {
			t.Fatalf("run %d reached %v", run, seen)
		}
	}
	if err := everyDatabase(func(_ string, database *sql.DB) error {
		_, err := keyvault.Open(database, next, "", true)
		return err
	}); err != nil {
		t.Errorf("an organisation does not open with the new secret: %v", err)
	}
}
