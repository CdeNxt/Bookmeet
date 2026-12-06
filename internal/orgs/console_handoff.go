package orgs

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/handler"
	"github.com/calnode/calnode/internal/server"
)

// The hand-off: how a "Sign in as" session started in the console reaches a browser tab
// of the customer app.
//
// The console is served on another origin (its own listener, over Tailscale), so it cannot
// set the customer app's session cookie. Instead its "Sign in as" answers with an address
// in the customer app that carries a one-time code, and the console's page opens it in a
// new tab. The customer app's public listener redeems the code here: it sets the support
// session's cookie and sends the tab to the admin.
//
// This route makes a session out of an address, so everything about the code is narrow:
//   - 32 random bytes; only its SHA-256 is kept, in the central database;
//   - it works once: the row is deleted in the same statement that reads it;
//   - it works for 60 seconds (handoffLife);
//   - it opens one session and no other: the "Sign in as" session the console had just
//     started and logged. The session's id is kept only encrypted with a key made from the
//     code itself, so the central database alone (or its backup) opens nothing;
//   - only the console's listener makes one (newHandoff has no route on the public
//     listener);
//   - an unknown, used or expired code gets the plain 404 of a missing page, nothing is
//     cached, no referrer is sent on, and the code is never written to a log (the request
//     log records the path alone);
//   - guesses are bounded per address (handoffLimit), on top of 256 random bits;
//   - a code nobody used in its minute ends the session it was for, and the log says so.
//
// What it cannot do: tie the code to the operator's own browser. Whoever has the address
// within its minute, before the console's page opens it, gets the session. The address
// goes from the console's listener to the console's page over Tailscale and nowhere else.
// docs/agent-notes/operator-console.md.

const (
	handoffPath = "/support/enter"
	handoffLife = 60 * time.Second
	// A code is 32 bytes in unpadded URL-safe base64.
	handoffCodeLen = 43
)

func handoffHash(code string) string {
	sum := sha256.Sum256([]byte("bookmeet support hand-off code\x00" + code))
	return hex.EncodeToString(sum[:])
}

// handoffSeal is the cipher that keeps a session id readable only by whoever holds the
// code. The key is made from the code and from nothing stored.
func handoffSeal(code string) (cipher.AEAD, error) {
	key := sha256.Sum256([]byte("bookmeet support hand-off seal\x00" + code))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// newHandoff makes the one-time address that opens a support session just started in an
// organisation. Only consoleSignInAs calls it.
func (m *Manager) newHandoff(ctx context.Context, org int64, sessionID string) (address string, until time.Time, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", until, err
	}
	code := base64.RawURLEncoding.EncodeToString(raw)
	hash := handoffHash(code)
	seal, err := handoffSeal(code)
	if err != nil {
		return "", until, err
	}
	nonce := make([]byte, seal.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", until, err
	}
	sealed := base64.RawStdEncoding.EncodeToString(seal.Seal(nonce, nonce, []byte(sessionID), []byte(hash)))
	until = time.Now().UTC().Add(handoffLife)
	if _, err := m.central.ExecContext(ctx, `
		INSERT INTO support_handoffs (code_hash, org_id, session_hash, sealed, expires_at) VALUES (?, ?, ?, ?, ?)`,
		hash, org, sessionHash(sessionID), sealed, until.Format(time.RFC3339Nano)); err != nil {
		return "", until, err
	}
	return strings.TrimRight(m.cfg.BaseURL, "/") + handoffPath + "?code=" + code, until, nil
}

// errNoHandoff is every way a code does not open a session. The caller answers them all
// the same.
var errNoHandoff = errors.New("no such hand-off")

// redeemHandoff spends a code. The row is deleted by the statement that reads it, so a
// code works once however many requests carry it at the same moment.
func (m *Manager) redeemHandoff(ctx context.Context, code string) (*organisation, string, error) {
	if len(code) != handoffCodeLen {
		return nil, "", errNoHandoff
	}
	hash := handoffHash(code)
	var stored, sessHash, sealed, expires string
	var org int64
	if err := m.central.QueryRowContext(ctx, `
		DELETE FROM support_handoffs WHERE code_hash = ?
		RETURNING code_hash, org_id, session_hash, sealed, expires_at`, hash).
		Scan(&stored, &org, &sessHash, &sealed, &expires); err != nil {
		return nil, "", errNoHandoff
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(hash)) != 1 {
		return nil, "", errNoHandoff
	}
	o := m.get(org)
	until, err := time.Parse(time.RFC3339Nano, expires)
	if err != nil || !time.Now().Before(until) {
		// Too late: the session it was for is ended, as the sweep would have.
		m.endUnopened(ctx, org, sessHash)
		return nil, "", errNoHandoff
	}
	box, err := base64.RawStdEncoding.DecodeString(sealed)
	seal, sealErr := handoffSeal(code)
	if err != nil || sealErr != nil || len(box) < seal.NonceSize() {
		return nil, "", errNoHandoff
	}
	plain, err := seal.Open(nil, box[:seal.NonceSize()], box[seal.NonceSize():], []byte(hash))
	if err != nil {
		return nil, "", errNoHandoff
	}
	sessionID := string(plain)
	// It opens the session the console started and logged, in that organisation, and only
	// while that session is still a "Sign in as" session there.
	if subtle.ConstantTimeCompare([]byte(sessionHash(sessionID)), []byte(sessHash)) != 1 ||
		o == nil || !o.handler.IsSupportSession(ctx, sessionID) {
		return nil, "", errNoHandoff
	}
	return o, sessionID, nil
}

// sweepHandoffs removes codes whose minute passed unused, and ends the sessions they were
// for: a "Sign in as" that never opened in a tab does not stay open for an hour.
func (m *Manager) sweepHandoffs(ctx context.Context) {
	rows, err := m.central.QueryContext(ctx, `
		DELETE FROM support_handoffs WHERE expires_at <= ? RETURNING org_id, session_hash`,
		time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		m.logger.ErrorContext(ctx, "console: sweep hand-offs", "error", err)
		return
	}
	type gone struct {
		org  int64
		hash string
	}
	var all []gone
	for rows.Next() {
		var g gone
		if rows.Scan(&g.org, &g.hash) == nil {
			all = append(all, g)
		}
	}
	_ = rows.Close()
	for _, g := range all {
		m.endUnopened(ctx, g.org, g.hash)
	}
}

// endUnopened ends the support session a spent or expired code was for, by its hash (the
// id itself is not kept anywhere readable), and writes the end to the log.
func (m *Manager) endUnopened(ctx context.Context, org int64, sessHash string) {
	if o := m.get(org); o != nil {
		o.handler.EndSupportSessionWhere(ctx, func(id string) bool {
			return subtle.ConstantTimeCompare([]byte(sessionHash(id)), []byte(sessHash)) == 1
		})
	}
	m.supportEndedHashed(ctx, sessHash)
}

// handoffLimit bounds how often one address may try a code.
func (m *Manager) handoffLimit(next http.HandlerFunc) http.HandlerFunc {
	limited := server.RateLimit(20, time.Minute)(next)
	return func(w http.ResponseWriter, r *http.Request) {
		handoffHeaders(w.Header())
		limited(w, r)
	}
}

func handoffHeaders(h http.Header) {
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Content-Type-Options", "nosniff")
}

// supportEnter handles GET /support/enter?code=… on the public listener: the tab the
// console opened. A good code sets the support session's cookie and goes to the admin;
// anything else is a page that is not there.
func (m *Manager) supportEnter(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	m.sweepHandoffs(ctx)
	o, sessionID, err := m.redeemHandoff(ctx, r.URL.Query().Get("code"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	m.logger.InfoContext(ctx, "console: a Sign in as session was opened in the app", "organisation", o.id)
	m.setCookie(w, handler.SessionCookieName, sessionID, int(handler.SupportSessionLength.Seconds()))
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}
