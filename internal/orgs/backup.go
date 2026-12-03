package orgs

// Backups of the central database and of every organisation after the first.
//
// Organisation 1 is backed up exactly as before: entrypoint.sh runs the program under
// Litestream with /etc/litestream.yml, and nothing here touches that replica. The other
// files appear while the program runs, so a second Litestream, owned by the program,
// follows them and is restarted when an organisation is added. Their replicas sit under
// the same address: <LITESTREAM_REPLICA_URL>/central.db and /orgs/<id>/calnode.db.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Backup follows the files organisation 1's Litestream does not. The zero value of
// ReplicaURL switches it off.
type Backup struct {
	ReplicaURL string // LITESTREAM_REPLICA_URL
	Binary     string // the litestream program; "litestream" when empty
	Layout     Layout
	Logger     *slog.Logger

	mu     sync.Mutex
	ids    []int64
	change chan struct{}
	done   chan struct{}
	cancel context.CancelFunc
}

// Enabled reports whether a replica and the program to write it are both there.
func (b *Backup) Enabled() bool {
	if b == nil || b.ReplicaURL == "" {
		return false
	}
	_, err := exec.LookPath(b.binary())
	return err == nil
}

func (b *Backup) binary() string {
	if b.Binary != "" {
		return b.Binary
	}
	return "litestream"
}

func (b *Backup) replicaFor(path string) string {
	rel, err := filepath.Rel(b.Layout.base(), path)
	if err != nil {
		rel = filepath.Base(path)
	}
	return strings.TrimRight(b.ReplicaURL, "/") + "/" + filepath.ToSlash(rel)
}

// Config is the Litestream configuration for the given database files. Endpoint, region
// and keys come from the same environment variables as organisation 1's.
func (b *Backup) Config(paths []string) string {
	var s strings.Builder
	s.WriteString("# Written by BookMeet; do not edit.\ndbs:\n")
	for _, p := range paths {
		fmt.Fprintf(&s, "  - path: %q\n    replicas:\n      - url: %q\n", p, b.replicaFor(p))
		if os.Getenv("LITESTREAM_ENDPOINT") != "" {
			s.WriteString("        endpoint: ${LITESTREAM_ENDPOINT}\n")
		}
		if os.Getenv("LITESTREAM_REGION") != "" {
			s.WriteString("        region: ${LITESTREAM_REGION}\n")
		}
	}
	return s.String()
}

func (b *Backup) writeConfig(name string, paths []string) (string, error) {
	file := filepath.Join(b.Layout.base(), name)
	return file, os.WriteFile(file, []byte(b.Config(paths)), 0o600)
}

// Restore brings back one database file that is missing. A file that exists is never
// touched, and a replica that does not exist yet is not an error.
func (b *Backup) Restore(ctx context.Context, path string) error {
	if !b.Enabled() {
		return nil
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	file, err := b.writeConfig("litestream-restore.yml", []string{path})
	if err != nil {
		return err
	}
	defer os.Remove(file)
	out, err := exec.CommandContext(ctx, b.binary(), "restore", "-config", file, "-if-replica-exists", path).CombinedOutput() // #nosec G204 -- fixed arguments; paths derive from configuration and organisation numbers
	if err != nil {
		return fmt.Errorf("restore %s: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RestoreAll brings back the central database and any organisation file that is missing.
// An error on the central database must stop the caller from creating an empty one, which
// would then be backed up over the real one.
func (b *Backup) RestoreAll(ctx context.Context) error {
	if !b.Enabled() {
		return nil
	}
	if err := b.Restore(ctx, b.Layout.CentralPath()); err != nil {
		return err
	}
	if _, err := os.Stat(b.Layout.CentralPath()); errors.Is(err, fs.ErrNotExist) {
		return nil // never backed up: a first start
	}
	central, err := OpenCentral(ctx, b.Layout)
	if err != nil {
		return err
	}
	defer central.Close()
	list, err := List(ctx, central)
	if err != nil {
		return err
	}
	for _, o := range list {
		if o.ID == DefaultOrg || !o.Ready {
			continue
		}
		if err := b.Restore(ctx, b.Layout.OrgDatabasePath(o.ID)); err != nil {
			b.Logger.Error("backup: organisation not restored; it will not be served", "organisation", o.ID, "error", err)
		}
	}
	return nil
}

// Follow tells the backup which organisations exist, starting it on first use.
func (b *Backup) Follow(ids []int64) {
	if !b.Enabled() {
		return
	}
	b.mu.Lock()
	b.ids = append([]int64(nil), ids...)
	if b.change == nil {
		ctx, cancel := context.WithCancel(context.Background())
		b.cancel, b.change, b.done = cancel, make(chan struct{}, 1), make(chan struct{})
		go b.run(ctx)
	}
	change := b.change
	b.mu.Unlock()
	select {
	case change <- struct{}{}:
	default:
	}
}

// Stop ends the second Litestream, letting it finish its last upload.
func (b *Backup) Stop() {
	if b == nil {
		return
	}
	b.mu.Lock()
	cancel, done := b.cancel, b.done
	b.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (b *Backup) paths() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []string{b.Layout.CentralPath()}
	for _, id := range b.ids {
		if id != DefaultOrg {
			out = append(out, b.Layout.OrgDatabasePath(id))
		}
	}
	return out
}

func (b *Backup) run(ctx context.Context) {
	defer close(b.done)
	var cmd *exec.Cmd
	exited := make(chan error, 1)
	stop := func() {
		if cmd == nil {
			return
		}
		_ = cmd.Process.Signal(syscall.SIGINT)
		select {
		case <-exited:
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
		cmd = nil
	}
	start := func() {
		file, err := b.writeConfig("litestream-orgs.yml", b.paths())
		if err != nil {
			b.Logger.Error("backup: write configuration", "error", err)
			return
		}
		c := exec.Command(b.binary(), "replicate", "-config", file) // #nosec G204 -- fixed arguments
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		if err := c.Start(); err != nil {
			b.Logger.Error("backup: start litestream", "error", err)
			return
		}
		cmd = c
		go func() { exited <- c.Wait() }()
		b.Logger.Info("backup: following organisation databases", "files", len(b.paths()))
	}
	retry := time.NewTicker(time.Minute)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			stop()
			return
		case <-b.change:
			stop()
			start()
		case err := <-exited:
			b.Logger.Error("backup: litestream stopped; starting it again within a minute", "error", err)
			cmd = nil
		case <-retry.C:
			if cmd == nil {
				start()
			}
		}
	}
}
