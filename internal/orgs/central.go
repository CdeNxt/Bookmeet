// Package orgs runs one service for many organisations, each with its own SQLite database
// holding today's schema, unchanged. A small central database holds what has to be known
// before an organisation can be chosen.
//
// This package is the only code that opens an organisation's database (openOrg), and the
// only code that decides which organisation serves a request (router.go).
//
// Organisation 1 is the database the install already had, left exactly where it was.
// See docs/agent-notes/organisations.md.
package orgs

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/db"
)

// DefaultOrg is the original database.
const DefaultOrg int64 = 1

// The central schema only ever gains tables and columns.
const centralSchema = `
CREATE TABLE IF NOT EXISTS organisations (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    ready      INTEGER NOT NULL DEFAULT 0, -- 0 while being created
    created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS public_names (
    kind       TEXT NOT NULL,              -- event | person | team
    name       TEXT NOT NULL,
    org_id     INTEGER NOT NULL REFERENCES organisations(id),
    claimed_at TEXT NOT NULL,
    PRIMARY KEY (kind, name)
);
CREATE TABLE IF NOT EXISTS memberships (
    email      TEXT NOT NULL,
    org_id     INTEGER NOT NULL REFERENCES organisations(id),
    role       TEXT NOT NULL,              -- owner | admin | member
    PRIMARY KEY (email, org_id)
);`

// centralColumns are the columns added to a central table after it was first made. They are
// added when the database is opened; one already there is left as it is, rows and all.
var centralColumns = []struct{ table, column string }{
	{"support_log", "reason TEXT NOT NULL DEFAULT ''"},           // why "Sign in as" was used
	{"console_actions", "before_state TEXT NOT NULL DEFAULT ''"}, // what it was
	{"console_actions", "after_state TEXT NOT NULL DEFAULT ''"},  // what it became
}

// Layout says where each database lives, all of it derived from the original database's
// path so nothing has to be stored.
type Layout struct {
	DatabaseURL string // organisation 1, as configured
	DataDir     string // organisation 1's uploads
}

func (l Layout) base() string { return filepath.Dir(db.FilePath(l.DatabaseURL)) }

// CentralPath is the central database file.
func (l Layout) CentralPath() string { return filepath.Join(l.base(), "central.db") }

// OrgDir holds everything belonging to an organisation other than the first.
func (l Layout) OrgDir(id int64) string {
	return filepath.Join(l.base(), "orgs", strconv.FormatInt(id, 10))
}

// OrgDatabasePath is an organisation's database file.
func (l Layout) OrgDatabasePath(id int64) string {
	if id == DefaultOrg {
		return db.FilePath(l.DatabaseURL)
	}
	return filepath.Join(l.OrgDir(id), "calnode.db")
}

// OrgDataDir is where an organisation's uploads go.
func (l Layout) OrgDataDir(id int64) string {
	if id == DefaultOrg {
		return l.DataDir
	}
	return l.OrgDir(id)
}

// OpenCentral opens (creating if needed) the central database and makes sure
// organisation 1 is recorded.
func OpenCentral(ctx context.Context, l Layout) (*sql.DB, error) {
	path := l.CentralPath()
	if strings.Contains(path, "?") {
		return nil, fmt.Errorf("orgs: unusable database path %q", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("orgs: create data directory: %w", err)
	}
	central, err := db.Open(path)
	if err != nil {
		return nil, fmt.Errorf("orgs: open central database: %w", err)
	}
	if _, err := central.ExecContext(ctx, centralSchema+consoleSchema+flagsSchema+invitationSchema+staffSchema+plansSchema); err != nil {
		_ = central.Close()
		return nil, fmt.Errorf("orgs: central schema: %w", err)
	}
	for _, c := range centralColumns {
		_, err := central.ExecContext(ctx, `ALTER TABLE `+c.table+` ADD COLUMN `+c.column) // #nosec G202 -- both are constants below
		if err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			_ = central.Close()
			return nil, fmt.Errorf("orgs: central schema: %w", err)
		}
	}
	if err := migrateStaffEmails(ctx, central); err != nil {
		_ = central.Close()
		return nil, fmt.Errorf("orgs: staff list: %w", err)
	}
	if _, err := central.ExecContext(ctx, betaSchema); err != nil {
		_ = central.Close()
		return nil, fmt.Errorf("orgs: beta signups: %w", err)
	}
	// Added in 1.58.3 for the queue. Only added, with defaults, so 1.58.2 runs on it.
	for _, c := range betaColumns {
		_, err := central.ExecContext(ctx, `ALTER TABLE beta_signups ADD COLUMN `+c) // #nosec G202 -- constants
		if err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			_ = central.Close()
			return nil, fmt.Errorf("orgs: beta signups: %w", err)
		}
	}
	if _, err := central.ExecContext(ctx,
		`INSERT OR IGNORE INTO organisations (id, name, ready, created_at) VALUES (?, 'First organisation', 1, ?)`,
		DefaultOrg, now()); err != nil {
		_ = central.Close()
		return nil, fmt.Errorf("orgs: record the first organisation: %w", err)
	}
	if err := startPlans(ctx, central); err != nil {
		_ = central.Close()
		return nil, fmt.Errorf("orgs: plans: %w", err)
	}
	return central, nil
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// Organisation is one row of the central list.
type Organisation struct {
	ID    int64
	Name  string
	Ready bool
}

// List returns every organisation, oldest first.
func List(ctx context.Context, central *sql.DB) ([]Organisation, error) {
	rows, err := central.QueryContext(ctx, `SELECT id, name, ready FROM organisations ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Organisation
	for rows.Next() {
		var o Organisation
		if err := rows.Scan(&o.ID, &o.Name, &o.Ready); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
