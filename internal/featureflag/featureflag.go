// Package featureflag switches BookMeet's major features on or off per person, so a new
// feature can go live switched off, be tried by the owner alone, then by chosen people,
// then by everyone, without a release.
//
// A flag only ever withholds. It is not a permission: every feature still checks the
// caller's role on the server, and nothing an agent or an MCP tool can call changes a flag.
// If the switches cannot be read, a flag is off.
//
// Which switch wins, for one person and one flag:
//  1. "off for everyone, forced" (the kill switch) beats everything;
//  2. then the person's own switch;
//  3. then the "everyone" switch;
//  4. then the default: on for the workspace owner, otherwise the flag's own default.
//
// The owner's default is on so the person running the installation tries every beta first.
// With one shared service for many organisations (option C in the owner's notes) this
// becomes the service's operator, not each organisation's owner.
package featureflag

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Key names one flag.
type Key string

// The flags. Each is one major feature; adding one is a code change, so a flag always has
// a feature behind it.
const (
	// AgentAssistant: the assistant tools in the owner's own AI app (Claude, ChatGPT):
	// personal links, booking for a guest, the cards.
	AgentAssistant Key = "agent_assistant"
	// Telegram: the Telegram assistant, and Telegram as a way to tell or ask the owner.
	Telegram Key = "telegram"
	// BookByChat: the AI chat on the public booking page.
	BookByChat Key = "book_by_chat"
	// Notetaker: transcripts and meeting notes from recorded calls.
	Notetaker Key = "notetaker"
	// SendFromGmail: an owner can connect their own Gmail to send their guests' emails from.
	SendFromGmail Key = "send_from_gmail"
	// LinksChat: the chat on the admin's Personal links page, where the person asks for a
	// personal link in plain words and gets BookMeet's card.
	LinksChat Key = "links_chat"
	// Zoom: the person can connect their own Zoom account and use Zoom as a meeting type's
	// location. Off for hosted accounts until Zoom has approved BookMeet's Zoom app, because
	// until then Zoom refuses anyone outside the app owner's own Zoom account.
	Zoom Key = "zoom"
)

// Def describes one flag.
type Def struct {
	Key         Key    `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Default is what a person who is not the owner gets with no switch set.
	Default bool `json:"default"`
	// UsesBookMeetAI: the feature runs on BookMeet's own AI key, so the installation pays.
	UsesBookMeetAI bool `json:"uses_bookmeet_ai"`
	// OffForOwner: the owner does not get this one early. For a feature that cannot work
	// until something outside BookMeet is set up, so it stays off until switched on.
	OffForOwner bool `json:"off_for_owner,omitempty"`
}

var defs = []Def{
	{AgentAssistant, "Assistant in Claude and ChatGPT",
		"Personal links, booking for a guest and the cards, in the person's own AI app.",
		true, false, false},
	{Telegram, "Telegram",
		"The Telegram assistant, and Telegram messages to tell or ask the person.",
		false, true, false},
	{BookByChat, "Chat on the booking page",
		"The AI chat on the person's public booking page.",
		false, true, false},
	{Notetaker, "Notetaker",
		"Transcripts and meeting notes from the person's recorded calls.",
		false, true, false},
	{SendFromGmail, "Send from my Gmail",
		"The person can connect their own Gmail so confirmations, reschedules and cancellations reach guests from their address. Needs Gmail's send permission on BookMeet's Google app.",
		false, false, true},
	{LinksChat, "Chat on the Personal links page",
		"The person asks for a personal link in plain words, in BookMeet's admin, and gets the same card as in Claude and ChatGPT. Needs the assistant in Claude and ChatGPT switched on too.",
		false, true, false},
	{Zoom, "Zoom links",
		"The person can connect their own Zoom account, and a meeting type set to Zoom gets a Zoom meeting for each booking. Needs BookMeet's Zoom app; people outside its owner's Zoom account can connect only once Zoom has approved it.",
		false, false, false},
}

// All returns every flag, in a stable order.
func All() []Def {
	out := make([]Def, len(defs))
	copy(out, defs)
	return out
}

// Lookup returns a flag's description.
func Lookup(k Key) (Def, bool) {
	for _, d := range defs {
		if d.Key == k {
			return d, true
		}
	}
	return Def{}, false
}

// State is one switch's position. A person's switch is On or Off; the "everyone" switch can
// also be ForcedOff, the kill switch.
type State string

const (
	On        State = "on"
	Off       State = "off"
	ForcedOff State = "forced_off"
)

// ErrInvalid is returned for an unknown flag, an unknown state, or a kill switch on one
// person (it only exists for everyone).
var ErrInvalid = errors.New("featureflag: invalid flag or state")

// refreshEvery bounds how stale the in-memory copy can be when another process (the local
// `calnode mcp` command, a second machine) changed a switch.
const refreshEvery = 30 * time.Second

// Store reads and writes the switches, keeping an in-memory copy so a check costs nothing.
type Store struct {
	db     *sql.DB
	logger *slog.Logger

	mu       sync.RWMutex
	loadedAt time.Time
	ok       bool
	everyone map[Key]State
	people   map[Key]map[string]State
	owners   map[string]bool
}

// New returns a Store over the database. Nothing is read until the first check.
func New(db *sql.DB, logger *slog.Logger) *Store {
	if logger == nil {
		logger = slog.Default()
	}
	return &Store{db: db, logger: logger}
}

// Enabled reports whether a flag is on for a person. An empty userID asks for someone not
// signed in (only the "everyone" switch and the flag's default apply). Off when the
// switches cannot be read, and for an unknown flag.
func (s *Store) Enabled(ctx context.Context, userID string, k Key) bool {
	def, known := Lookup(k)
	if !known || !s.fresh(ctx) {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.everyone[k]
	if all == ForcedOff {
		return false
	}
	if userID != "" {
		if st, set := s.people[k][userID]; set {
			return st == On
		}
	}
	switch all {
	case On:
		return true
	case Off:
		return false
	}
	return def.Default || (userID != "" && s.owners[userID] && !def.OffForOwner)
}

// Person reports one person's own switch for a flag, and whether they have one. It is for
// an organisation whose flags are otherwise decided elsewhere (an account on the shared
// service): there only the person's own switch is read from this store. When the switches
// cannot be read it answers "off, set", as every unreadable switch reads as off.
func (s *Store) Person(ctx context.Context, userID string, k Key) (on, set bool) {
	if _, known := Lookup(k); !known || userID == "" {
		return false, false
	}
	if !s.fresh(ctx) {
		return false, true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.people[k][userID]
	return st == On, ok
}

// fresh loads the switches when they are missing or old, and reports whether a good copy
// is held. A failed load keeps nothing: the flags read as off and the next check tries again.
func (s *Store) fresh(ctx context.Context) bool {
	s.mu.RLock()
	good := s.ok && time.Since(s.loadedAt) < refreshEvery
	s.mu.RUnlock()
	if good {
		return true
	}
	if err := s.load(ctx); err != nil {
		s.logger.WarnContext(ctx, "feature flags: load failed, flags read as off", "error", err)
		s.mu.Lock()
		s.ok = false
		s.mu.Unlock()
		return false
	}
	return true
}

func (s *Store) load(ctx context.Context) error {
	everyone := map[Key]State{}
	people := map[Key]map[string]State{}
	owners := map[string]bool{}

	rows, err := s.db.QueryContext(ctx, `SELECT flag, COALESCE(user_id, ''), state FROM feature_flag_overrides`)
	if err != nil {
		return fmt.Errorf("read switches: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var flag, userID, state string
		if err := rows.Scan(&flag, &userID, &state); err != nil {
			return fmt.Errorf("read switches: %w", err)
		}
		k := Key(flag)
		if userID == "" {
			everyone[k] = State(state)
			continue
		}
		if people[k] == nil {
			people[k] = map[string]State{}
		}
		people[k][userID] = State(state)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read switches: %w", err)
	}

	orows, err := s.db.QueryContext(ctx, `SELECT id FROM users WHERE is_owner = 1 AND archived_at IS NULL`)
	if err != nil {
		return fmt.Errorf("read owners: %w", err)
	}
	defer orows.Close()
	for orows.Next() {
		var id string
		if err := orows.Scan(&id); err != nil {
			return fmt.Errorf("read owners: %w", err)
		}
		owners[id] = true
	}
	if err := orows.Err(); err != nil {
		return fmt.Errorf("read owners: %w", err)
	}

	s.mu.Lock()
	s.everyone, s.people, s.owners = everyone, people, owners
	s.ok, s.loadedAt = true, time.Now()
	s.mu.Unlock()
	return nil
}

// Invalidate drops the in-memory copy, so the next check reads the database. Call it when
// who owns the workspace changes.
func (s *Store) Invalidate() {
	s.mu.Lock()
	s.ok = false
	s.mu.Unlock()
}

// Set changes one switch. userID "" is the "everyone" switch. State "" clears the switch
// (back to what comes next in the order). setBy is the person who changed it, kept for the
// record. The caller has already checked that setBy may change flags.
func (s *Store) Set(ctx context.Context, k Key, userID string, st State, setBy string) error {
	if _, known := Lookup(k); !known {
		return ErrInvalid
	}
	switch st {
	case "", On, Off:
	case ForcedOff:
		if userID != "" {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}

	var err error
	switch {
	case st == "" && userID == "":
		_, err = s.db.ExecContext(ctx, `DELETE FROM feature_flag_overrides WHERE flag = ? AND user_id IS NULL`, string(k))
	case st == "":
		_, err = s.db.ExecContext(ctx, `DELETE FROM feature_flag_overrides WHERE flag = ? AND user_id = ?`, string(k), userID)
	default:
		now := time.Now().UTC().Format(time.RFC3339)
		var uid any
		if userID != "" {
			uid = userID
		}
		// Two statements in one transaction rather than an upsert: the "everyone" row has a
		// NULL user, which a plain UNIQUE constraint cannot match.
		err = s.replace(ctx, k, uid, st, setBy, now)
	}
	if err != nil {
		return fmt.Errorf("featureflag: set %s: %w", k, err)
	}
	s.Invalidate()
	return nil
}

func (s *Store) replace(ctx context.Context, k Key, uid any, st State, setBy, now string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if uid == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM feature_flag_overrides WHERE flag = ? AND user_id IS NULL`, string(k))
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM feature_flag_overrides WHERE flag = ? AND user_id = ?`, string(k), uid)
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO feature_flag_overrides (flag, user_id, state, set_by, updated_at)
		VALUES (?, ?, ?, ?, ?)`, string(k), uid, string(st), setBy, now); err != nil {
		return err
	}
	return tx.Commit()
}

// Switches is every switch that is set, for the owner's page.
type Switches struct {
	Everyone map[Key]State            `json:"everyone"`
	People   map[Key]map[string]State `json:"people"`
}

// Current returns the switches as stored, read fresh from the database.
func (s *Store) Current(ctx context.Context) (Switches, error) {
	if err := s.load(ctx); err != nil {
		return Switches{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Switches{Everyone: map[Key]State{}, People: map[Key]map[string]State{}}
	for k, v := range s.everyone {
		out.Everyone[k] = v
	}
	for k, m := range s.people {
		cp := make(map[string]State, len(m))
		for u, v := range m {
			cp[u] = v
		}
		out.People[k] = cp
	}
	return out, nil
}
