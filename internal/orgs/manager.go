package orgs

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/calnode/calnode/internal/billing"
	"github.com/calnode/calnode/internal/config"
	"github.com/calnode/calnode/internal/featureflag"
	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/server"
)

// reloadEvery is how often a running server looks for newly created organisations.
const reloadEvery = 2 * time.Second

// organisation is one organisation, loaded: its own handler, clients, routes, rate limits
// and background workers, all built over its own database.
type organisation struct {
	id      int64
	db      *sql.DB
	handler *handler.Handler
	routes  *server.RouteMux
	drain   func()
}

// Manager holds every organisation and routes requests between them.
type Manager struct {
	cfg     config.Config // organisation 1's configuration, with its data key
	secrets Secrets
	layout  Layout
	central *sql.DB
	logger  *slog.Logger
	ctx     context.Context

	mu     sync.RWMutex
	orgs   map[int64]*organisation
	loadMu sync.Mutex // one organisation is opened at a time
	failed map[int64]bool

	flags accountFlags    // which features each organisation has (flags.go)
	plans accountPlans    // which plan each organisation is on (plans.go)
	bill  *billing.Client // BookMeet's own subscription (billing.go); nil when not set up

	router http.Handler
	// OnChange runs after organisations are added (the backup follows them).
	onChange func(ids []int64)
}

// Start loads every organisation and begins serving. defaultDB is organisation 1's
// database, already migrated, and cfg carries its data key, as for a single database.
func Start(ctx context.Context, cfg *config.Config, secrets Secrets, central, defaultDB *sql.DB, logger *slog.Logger, onChange func([]int64)) (*Manager, error) {
	m := &Manager{
		cfg:      *cfg,
		secrets:  secrets,
		layout:   Layout{DatabaseURL: cfg.DatabaseURL, DataDir: cfg.DataDir},
		central:  central,
		logger:   logger,
		ctx:      ctx,
		orgs:     map[int64]*organisation{},
		failed:   map[int64]bool{},
		onChange: onChange,
	}
	m.startBilling(ctx)
	first := m.build(DefaultOrg, defaultDB, cfg, m.platformMail(), logger)
	first.handler.SetOperator(operatorFromEnv()) // organisation 1 alone can hold the operator
	logger.InfoContext(ctx, "operator console", "status", first.handler.OperatorStatus(ctx))
	m.orgs[DefaultOrg] = first
	m.ensureOwner(ctx) // the console's owner is recorded at the first start (console_staff.go)
	m.syncCentral(ctx, first)
	m.router = m.newRouter(cfg)
	m.Reload(ctx)
	if m.onChange != nil {
		m.onChange(m.IDs())
	}
	go func() {
		t := time.NewTicker(reloadEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.Reload(ctx)
			}
		}
	}()
	return m, nil
}

// Handler serves every organisation.
func (m *Manager) Handler() http.Handler {
	return m.withConsoleHost(server.Wrap(&m.cfg, m.logger, m.router))
}

// Drain blocks until every organisation's background worker has finished its cycle.
func (m *Manager) Drain() {
	for _, o := range m.loaded() {
		o.drain()
	}
}

// Close closes the databases this manager opened (all but organisation 1's).
func (m *Manager) Close() {
	for _, o := range m.loaded() {
		if o.id != DefaultOrg {
			_ = o.db.Close()
		}
	}
}

// IDs returns the organisations being served, oldest first.
func (m *Manager) IDs() []int64 {
	var ids []int64
	for _, o := range m.loaded() {
		ids = append(ids, o.id)
	}
	return ids
}

// loaded returns the loaded organisations, oldest first.
func (m *Manager) loaded() []*organisation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*organisation, 0, len(m.orgs))
	for _, o := range m.orgs {
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b *organisation) int { return int(a.id - b.id) })
	return out
}

func (m *Manager) get(id int64) *organisation {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.orgs[id]
}

// Reload opens organisations that have appeared since the last look. One that cannot be
// opened is logged and left out; the others, and booking for them, carry on.
func (m *Manager) Reload(ctx context.Context) {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	list, err := List(ctx, m.central)
	if err != nil {
		if ctx.Err() == nil {
			m.logger.Error("organisations: cannot read the list", "error", err)
		}
		return
	}
	// All keys are unlocked first and the organisations built afterwards. Unlocking one
	// takes 64 MB for a moment; doing it before the others take up room keeps the peak
	// within a small machine.
	var opened []*unlocked
	for _, o := range list {
		if !o.Ready || o.ID == DefaultOrg || m.get(o.ID) != nil || m.failed[o.ID] {
			continue
		}
		u, err := m.open(o.ID)
		if err != nil {
			m.giveUp(o.ID, err)
			continue
		}
		opened = append(opened, u)
	}
	added := false
	for _, u := range opened {
		loaded, err := m.load(u)
		if err != nil {
			_ = u.db.Close()
			m.giveUp(u.id, err)
			continue
		}
		m.syncCentral(ctx, loaded)
		m.mu.Lock()
		m.orgs[u.id] = loaded
		m.mu.Unlock()
		added = true
		m.logger.Info("organisation loaded", "organisation", u.id)
	}
	if added && m.onChange != nil {
		m.onChange(m.IDs())
	}
}

// giveUp leaves an organisation out until restart: a broken database would otherwise be
// retried, and logged, every few seconds.
func (m *Manager) giveUp(id int64, err error) {
	m.failed[id] = true
	m.logger.Error("organisation not served", "organisation", id, "error", err)
}

// unlocked is an organisation's database, opened, with its data key.
type unlocked struct {
	id  int64
	db  *sql.DB
	dek string
}

func (m *Manager) open(id int64) (u *unlocked, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic while opening: %v", p)
		}
	}()
	// Opening never creates a database: a missing file means lost data or a failed
	// restore, and an empty one in its place would be served, and backed up, as real.
	if _, err := os.Stat(m.layout.OrgDatabasePath(id)); err != nil {
		return nil, fmt.Errorf("database file: %w", err)
	}
	database, dek, err := openOrg(m.layout, id, m.secrets, devMode(&m.cfg))
	if err != nil {
		return nil, err
	}
	return &unlocked{id: id, db: database, dek: dek}, nil
}

func (m *Manager) load(u *unlocked) (o *organisation, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic while loading: %v", p)
		}
	}()
	id := u.id
	cfg := m.cfg
	cfg.DatabaseURL = m.layout.OrgDatabasePath(id)
	cfg.DataDir = m.layout.OrgDataDir(id)
	cfg.EncryptionKey = u.dek
	// The service's own mail and Google app are shared (see the note on install-wide
	// settings); an organisation's saved settings still win. Environment SMTP must not
	// be copied into its database, where its admin would see it.
	platformMail := m.platformMail()
	cfg.SMTPHost, cfg.SMTPPass = "", ""
	// The Zoom app in the environment is BookMeet's own and shared, as the Google app is:
	// one registered redirect address. Each person connects their own Zoom account, and
	// the tokens are kept in their organisation's database under its own key. The `zoom`
	// flag withholds it per account (off for a new one).
	if cfg.GoogleClientID == "" {
		first := m.get(DefaultOrg)
		var key [32]byte
		if b, err := hex.DecodeString(m.cfg.EncryptionKey); err == nil {
			copy(key[:], b)
		}
		if g, err := handler.LoadGoogleSettingsFromDB(first.db, key); err == nil && g != nil {
			cfg.GoogleClientID, cfg.GoogleClientSecret = g.ClientID, g.ClientSecret
		}
	}
	return m.build(id, u.db, &cfg, platformMail, m.logger.With("organisation", id)), nil
}

// platformMail is the BookMeet sender: the service's own address and how it delivers, from
// the server's configuration. Nil until it is set. It is never the first organisation's
// own mail settings: an organisation must not send as another one's owner.
func (m *Manager) platformMail() *handler.SMTPConfig {
	c := &m.cfg
	if c.SenderAddress == "" || (c.SenderSMTPHost == "" && c.SenderResendKey == "") {
		return nil
	}
	return &handler.SMTPConfig{
		Host: c.SenderSMTPHost, Port: c.SenderSMTPPort, User: c.SenderSMTPUser, Pass: c.SenderSMTPPass,
		TLS: c.SenderSMTPTLS, StartTLS: c.SenderSMTPStartTLS,
		From: c.SenderAddress, FromName: c.SenderName, ResendAPIKey: c.SenderResendKey,
	}
}

func (m *Manager) build(id int64, database *sql.DB, cfg *config.Config, platformMail *handler.SMTPConfig, logger *slog.Logger) *organisation {
	h, drain := server.BuildHandler(m.ctx, cfg, database, logger,
		server.ForOrganisation(id, &claimer{m: m, org: id}, platformMail))
	h.OnSupportEnd(m.supportEnded)
	if id != DefaultOrg {
		h.SetHosted(true)
		// Every other organisation's features are the operator's to switch, not its owner's.
		h.SetAccountFlags(func(ctx context.Context, k featureflag.Key) bool { return m.flagOn(ctx, id, k) })
		// And its plan, which decides how many links and calendars it may have (plans.go).
		h.SetAccountPlan(func(ctx context.Context) handler.PlanInfo { return m.planOf(ctx, id) })
		// And paying for Pro (billing.go).
		h.SetBilling(&orgBilling{m: m, org: id})
	}
	// Zoom's removal notice names a Zoom user, not an organisation, and one Zoom account
	// may be connected in several: every loaded organisation is searched.
	h.SetZoomRemoveEverywhere(func(ctx context.Context, zoomUserID string) int64 {
		var n int64
		for _, o := range m.loaded() {
			n += o.handler.RemoveZoomUser(ctx, zoomUserID)
		}
		return n
	})
	return &organisation{id: id, db: database, handler: h, routes: server.Routes(h, cfg), drain: drain}
}

// syncCentral records an organisation's public names and members centrally. Both are
// indexes: the organisation's own database stays the truth.
func (m *Manager) syncCentral(ctx context.Context, o *organisation) {
	names, err := o.handler.PublicNameList(ctx)
	if err != nil {
		m.logger.Error("organisations: read public names", "organisation", o.id, "error", err)
	}
	for _, n := range names {
		if _, err := m.central.ExecContext(ctx,
			`INSERT OR IGNORE INTO public_names (kind, name, org_id, claimed_at) VALUES (?, ?, ?, ?)`,
			n[0], n[1], o.id, now()); err != nil {
			m.logger.Error("organisations: record public name", "organisation", o.id, "error", err)
			continue
		}
		var holder int64
		if err := m.central.QueryRowContext(ctx,
			`SELECT org_id FROM public_names WHERE kind = ? AND name = ?`, n[0], n[1]).Scan(&holder); err == nil && holder != o.id {
			m.logger.Warn("organisations: two use the same public address; the first keeps it",
				"kind", n[0], "name", n[1], "keeps", holder, "also", o.id)
		}
	}
	members, err := o.handler.Members(ctx)
	if err != nil {
		m.logger.Error("organisations: read members", "organisation", o.id, "error", err)
		return
	}
	for _, p := range members {
		if _, err := m.central.ExecContext(ctx,
			`INSERT INTO memberships (email, org_id, role) VALUES (?, ?, ?)
			 ON CONFLICT (email, org_id) DO UPDATE SET role = excluded.role`,
			strings.ToLower(p.Email), o.id, p.Role); err != nil {
			m.logger.Error("organisations: record member", "organisation", o.id, "error", err)
		}
	}
}

// claimer reserves public names for one organisation.
type claimer struct {
	m   *Manager
	org int64
}

// Claim gives the name to the organisation unless another one has ever held it. A name is
// not handed on after a rename or deletion: links and embeds carrying it are still out in
// the world, and guests who follow one must not reach a different organisation.
func (c *claimer) Claim(ctx context.Context, kind, name string) (bool, error) {
	if _, err := c.m.central.ExecContext(ctx,
		`INSERT OR IGNORE INTO public_names (kind, name, org_id, claimed_at) VALUES (?, ?, ?, ?)`,
		kind, name, c.org, now()); err != nil {
		return false, err
	}
	var holder int64
	if err := c.m.central.QueryRowContext(ctx,
		`SELECT org_id FROM public_names WHERE kind = ? AND name = ?`, kind, name).Scan(&holder); err != nil {
		return false, err
	}
	return holder == c.org, nil
}
