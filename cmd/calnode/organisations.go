package main

import (
	"bufio"
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/db"
	"github.com/calnode/calnode/internal/keyvault"
	"github.com/calnode/calnode/internal/orgs"
	"github.com/calnode/calnode/internal/server"
)

func layout(cfg *config.Config) orgs.Layout {
	return orgs.Layout{DatabaseURL: cfg.DatabaseURL, DataDir: cfg.DataDir}
}

// serve builds the application over every organisation. If anything about organisations
// fails, the original database is served on its own, as before: booking does not depend
// on the central database. BOOKMEET_ORGANISATIONS=off asks for that on purpose.
//
// drain waits for background work and may run while requests are still finishing; stop
// closes what organisations opened and must come after both.
//
// console, when not nil, starts the operator console's own listener (startConsole). It is
// nil whenever organisations are not being served: there is no console then.
func serve(ctx context.Context, cfg *config.Config, secrets orgs.Secrets, database *sql.DB, logger *slog.Logger) (h http.Handler, console func() (string, http.Handler, error), drain, stop func()) {
	single := func() (http.Handler, func() (string, http.Handler, error), func(), func()) {
		h, drain := server.New(ctx, cfg, database, logger)
		return h, nil, drain, func() {}
	}
	if cfg.DemoMode || os.Getenv("BOOKMEET_ORGANISATIONS") == "off" {
		return single()
	}
	backup := &orgs.Backup{ReplicaURL: os.Getenv("LITESTREAM_REPLICA_URL"), Layout: layout(cfg), Logger: logger}
	if err := backup.RestoreAll(ctx); err != nil {
		logger.Error("organisations: restore failed; serving the first organisation only", "error", err)
		return single()
	}
	central, err := orgs.OpenCentral(ctx, layout(cfg))
	if err != nil {
		logger.Error("organisations: serving the first organisation only", "error", err)
		return single()
	}
	m, err := orgs.Start(ctx, cfg, secrets, central, database, logger, backup.Follow)
	if err != nil {
		logger.Error("organisations: serving the first organisation only", "error", err)
		_ = central.Close()
		return single()
	}
	return m.Handler(), m.Console, m.Drain, func() {
		backup.Stop()
		m.Close()
		_ = central.Close()
	}
}

// startConsole opens the operator console's own listener when BOOKMEET_CONSOLE=tailnet:
// on the loopback address only, for `tailscale serve` on the same machine to forward to
// (internal/orgs/console_tailnet.go). It is never fatal: the app serves the same without
// it. The returned server is nil when nothing was started.
func startConsole(cfg *config.Config, console func() (string, http.Handler, error), logger *slog.Logger) *http.Server {
	if !orgs.ConsoleWanted() {
		if v := os.Getenv("BOOKMEET_CONSOLE"); v != "" {
			logger.Warn("console: BOOKMEET_CONSOLE is not \"tailnet\" or \"cloudflare\"; its own listener is off", "value", v)
		}
		return nil
	}
	if console == nil {
		logger.Warn("console: its own listener needs organisations; it is off")
		return nil
	}
	addr, h, err := console()
	if err != nil {
		logger.Error("console: its own listener is off", "error", err)
		return nil
	}
	if _, port, _ := net.SplitHostPort(addr); port == cfg.Port {
		logger.Error("console: BOOKMEET_CONSOLE_PORT is the app's own port; its own listener is off", "port", port)
		return nil
	}
	s := &http.Server{
		Addr:         addr,
		Handler:      h,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	go func() {
		logger.Info("console listening on the loopback address only", "addr", addr)
		if err := s.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("console: listener stopped", "error", err)
		}
	}()
	return s
}

// runOrg is invoked as: calnode org list
// or: calnode org create --name "Studio" --owner "Ada" --email ada@example.com [--timezone Europe/London]
//
// The new owner's password is read from the first line of standard input, so it never
// appears in a command line or a log. A running server picks the organisation up within
// seconds.
func runOrg(args []string) {
	fail := func(format string, a ...any) {
		fmt.Fprintf(os.Stderr, "error: "+format+"\n", a...)
		os.Exit(1)
	}
	if len(args) == 0 || (args[0] != "list" && args[0] != "create") {
		fail("usage: calnode org list | calnode org create --owner NAME --email ADDRESS [--name NAME] [--timezone ZONE]  (password on standard input)")
	}
	ctx := context.Background()
	cfg := config.Load()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	central, err := orgs.OpenCentral(ctx, layout(cfg))
	if err != nil {
		fail("%v", err)
	}
	defer central.Close()

	if args[0] == "list" {
		list, err := orgs.List(ctx, central)
		if err != nil {
			fail("%v", err)
		}
		for _, o := range list {
			fmt.Printf("%d\tready=%t\t%s\n", o.ID, o.Ready, o.Name)
		}
		return
	}

	f := flag.NewFlagSet("org create", flag.ExitOnError)
	name := f.String("name", "", "the organisation's name (defaults to the owner's)")
	owner := f.String("owner", "", "the owner's name")
	email := f.String("email", "", "the owner's email address")
	zone := f.String("timezone", "UTC", "the owner's IANA time zone")
	_ = f.Parse(args[1:])
	password, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if password = strings.TrimRight(password, "\r\n"); password == "" {
		fail("no password on standard input (%v)", err)
	}
	platform, _, _, err := keyvault.ResolvePlatformSecret(cfg.EncryptionKey, db.FilePath(cfg.DatabaseURL))
	if err != nil {
		fail("%v", err)
	}
	id, err := orgs.Create(ctx, central, cfg, orgs.Secrets{Platform: platform, Recovery: cfg.RecoverySecret},
		*name, orgs.Owner{Name: *owner, Email: *email, Password: password, Timezone: *zone}, logger)
	if err != nil {
		fail("%v", err)
	}
	fmt.Printf("organisation %d created\n", id)
}

// everyDatabase runs fn on organisation 1's database and then on each other
// organisation's: they are all wrapped by the same platform secret, so a change to it has
// to reach all of them.
func everyDatabase(fn func(name string, database *sql.DB) error) error {
	cfg := config.Load()
	l := layout(cfg)
	paths := map[int64]string{orgs.DefaultOrg: l.OrgDatabasePath(orgs.DefaultOrg)}
	ids := []int64{orgs.DefaultOrg}
	if _, err := os.Stat(l.CentralPath()); err == nil {
		central, err := orgs.OpenCentral(context.Background(), l)
		if err != nil {
			return err
		}
		defer central.Close()
		list, err := orgs.List(context.Background(), central)
		if err != nil {
			return err
		}
		for _, o := range list {
			if o.ID != orgs.DefaultOrg && o.Ready {
				ids = append(ids, o.ID)
				paths[o.ID] = l.OrgDatabasePath(o.ID)
			}
		}
	}
	for _, id := range ids {
		if _, err := os.Stat(paths[id]); err != nil {
			return fmt.Errorf("organisation %d: %w", id, err)
		}
		database, err := db.Open(paths[id])
		if err != nil {
			return fmt.Errorf("organisation %d: %w", id, err)
		}
		err = fn(fmt.Sprintf("organisation %d", id), database)
		_ = database.Close()
		if err != nil {
			return fmt.Errorf("organisation %d: %w", id, err)
		}
	}
	return nil
}
