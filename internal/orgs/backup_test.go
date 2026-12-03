package orgs

import (
	"path/filepath"
	"strings"
	"testing"
)

// Every organisation's replica sits under the same address, at its own place.
func TestBackupConfigGivesEachFileItsOwnReplica(t *testing.T) {
	t.Setenv("LITESTREAM_ENDPOINT", "")
	t.Setenv("LITESTREAM_REGION", "auto")
	dir := t.TempDir()
	l := Layout{DatabaseURL: "sqlite://" + filepath.Join(dir, "calnode.db"), DataDir: dir}
	b := &Backup{ReplicaURL: "s3://bucket/db/", Layout: l, Logger: quiet}
	got := b.Config([]string{l.CentralPath(), l.OrgDatabasePath(2), l.OrgDatabasePath(3)})
	for _, want := range []string{
		`url: "s3://bucket/db/central.db"`,
		`url: "s3://bucket/db/orgs/2/calnode.db"`,
		`url: "s3://bucket/db/orgs/3/calnode.db"`,
		"region: ${LITESTREAM_REGION}",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("config is missing %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "endpoint") || strings.Contains(got, l.OrgDatabasePath(1)+`"`) {
		t.Errorf("config:\n%s", got)
	}
}

func TestBackupIsOffWithoutAReplica(t *testing.T) {
	if (&Backup{}).Enabled() || (*Backup)(nil).Enabled() {
		t.Error("enabled with no replica address")
	}
}
