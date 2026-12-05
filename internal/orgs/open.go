package orgs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"

	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/keyvault"
)

// Secrets are the install-wide secrets every organisation's key vault is opened with.
// Each organisation still has its own data key, inside its own database.
type Secrets struct {
	Platform string // CALNODE_ENCRYPTION_KEY, or the generated one
	Recovery string // CALNODE_RECOVERY_SECRET, may be empty
}

// openOrg is the one place an organisation's database is opened (organisation 1's is
// opened by the program's start-up and handed in). It migrates the database and opens its
// key vault, and returns the organisation's data key. Callers serialise: goose keeps
// global state.
func openOrg(l Layout, id int64, s Secrets, devMode bool) (*sql.DB, string, error) {
	if id == DefaultOrg {
		return nil, "", errors.New("orgs: organisation 1 is opened at start-up")
	}
	if err := os.MkdirAll(l.OrgDir(id), 0o750); err != nil {
		return nil, "", fmt.Errorf("orgs: create organisation directory: %w", err)
	}
	database, err := db.Open(l.OrgDatabasePath(id))
	if err != nil {
		return nil, "", fmt.Errorf("orgs: open organisation %d: %w", id, err)
	}
	if err := db.Migrate(database); err != nil {
		_ = database.Close()
		return nil, "", fmt.Errorf("orgs: migrate organisation %d: %w", id, err)
	}
	// Migrating a new database leaves tens of MB to collect. Collect it before the key
	// derivation takes its 64 MB, not after: on a small machine the two do not fit together.
	debug.FreeOSMemory()
	vault, err := keyvault.Open(database, s.Platform, s.Recovery, devMode)
	if err != nil {
		_ = database.Close()
		return nil, "", fmt.Errorf("orgs: key vault of organisation %d: %w", id, err)
	}
	// Deriving the key just used 64 MB. Collect it now, so that opening many
	// organisations reuses that memory instead of piling it up on a small machine.
	debug.FreeOSMemory()
	return database, vault.DEKHex(), nil
}

func devMode(cfg *config.Config) bool { return !strings.HasPrefix(cfg.BaseURL, "https://") }

// Owner is the person a new organisation is created for.
type Owner struct {
	Name, Email, Password, Timezone string
}

// Create adds an organisation with its own database and owner. A running server notices
// it within a few seconds (Manager.Reload). Nothing is visible until the owner exists.
func Create(ctx context.Context, central *sql.DB, cfg *config.Config, s Secrets, name string, owner Owner, logger *slog.Logger) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.TrimSpace(owner.Name)
	}
	res, err := central.ExecContext(ctx,
		`INSERT INTO organisations (name, ready, created_at) VALUES (?, 0, ?)`, name, now())
	if err != nil {
		return 0, fmt.Errorf("orgs: record organisation: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	l := Layout{DatabaseURL: cfg.DatabaseURL, DataDir: cfg.DataDir}
	// The row is kept if what follows fails: it stays not ready, is never served, and its
	// number is never reused for someone else's data.
	database, dek, err := openOrg(l, id, s, devMode(cfg))
	if err != nil {
		return 0, err
	}
	defer database.Close()
	h := handler.New(database, logger)
	h.SetEncKey(dek)
	if _, err := h.CreateOwner(ctx, owner.Name, owner.Email, owner.Password, owner.Timezone); err != nil {
		return 0, fmt.Errorf("orgs: create owner: %w", err)
	}
	if _, err := central.ExecContext(ctx, `UPDATE organisations SET ready = 1 WHERE id = ?`, id); err != nil {
		return 0, fmt.Errorf("orgs: mark ready: %w", err)
	}
	return id, nil
}
