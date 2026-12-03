package db_test

import (
	"database/sql"
	"os"
	"testing"

	"github.com/calnode/calnode/internal/db"
	"github.com/pressly/goose/v3"
)

func migrateTo92With(t *testing.T, seed ...string) *sql.DB {
	t.Helper()
	database, err := db.Open("sqlite://:memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	goose.SetBaseFS(os.DirFS("."))
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(database, "migrations", 92); err != nil {
		t.Fatal(err)
	}
	for _, q := range seed {
		if _, err := database.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	return database
}

func owners(t *testing.T, database *sql.DB) map[string]bool {
	t.Helper()
	rows, err := database.Query(`SELECT id FROM users WHERE is_owner = 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[id] = true
	}
	return out
}

// An installation claimed before the fix has an admin and no owner: 00094 makes the
// earliest admin the owner and changes nobody else.
func TestMigrate_claimedInstallGetsAnOwner(t *testing.T) {
	database := migrateTo92With(t,
		`INSERT INTO users (id,email,name,created_at) VALUES ('member','m@example.com','M','2026-01-01T00:00:00Z')`,
		`INSERT INTO users (id,email,name,is_admin,created_at) VALUES ('claimer','c@example.com','C',1,'2026-01-02T00:00:00Z')`,
		`INSERT INTO users (id,email,name,is_admin,created_at) VALUES ('admin2','a@example.com','A',1,'2026-01-03T00:00:00Z')`,
	)
	if got := owners(t, database); len(got) != 1 || !got["claimer"] {
		t.Errorf("owners after 00094 = %v, want only the earliest admin", got)
	}
	var memberAdmin int
	if err := database.QueryRow(`SELECT is_admin FROM users WHERE id='member'`).Scan(&memberAdmin); err != nil {
		t.Fatal(err)
	}
	if memberAdmin != 0 {
		t.Error("00094 made a member an admin")
	}
}

// Where an owner exists, 00094 changes nothing.
func TestMigrate_existingOwnerIsKept(t *testing.T) {
	database := migrateTo92With(t,
		`INSERT INTO users (id,email,name,is_admin,created_at) VALUES ('admin','a@example.com','A',1,'2026-01-01T00:00:00Z')`,
		`INSERT INTO users (id,email,name,is_admin,is_owner,created_at) VALUES ('owner','o@example.com','O',1,1,'2026-01-02T00:00:00Z')`,
	)
	if got := owners(t, database); len(got) != 1 || !got["owner"] {
		t.Errorf("owners after 00094 = %v, want the existing owner only", got)
	}
}
