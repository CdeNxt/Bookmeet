package handler

// Bookmeet: one service, a database per organisation. This file is everything the
// organisation router (internal/orgs) needs from a handler: "is this credential or public
// name yours?", the public-name claim, and creating a new organisation's owner. Each
// Handler still sees only its own database; nothing here reaches another organisation.

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/calnode/calnode/internal/uid"
)

// Public name kinds. Each is one namespace across every organisation, because the URL
// (/book/{slug}, /u/{handle}, /team/{slug}) carries nothing else.
const (
	NameEventType = "event"
	NamePerson    = "person"
	NameTeam      = "team"
)

// PublicNames reserves a public name for this organisation. A nil PublicNames (a single
// database, as in tests) reserves nothing.
type PublicNames interface {
	// Claim returns false when another organisation already has the name.
	Claim(ctx context.Context, kind, name string) (bool, error)
}

// SetPublicNames plugs in the install-wide name registry.
func (h *Handler) SetPublicNames(n PublicNames) { h.names = n }

// SetOrganisation records which organisation this handler serves. Organisation 1 is the
// original database, and its addresses stay exactly as they were.
func (h *Handler) SetOrganisation(id int64) { h.orgID = id }

// orgParam is appended to the few public addresses that name nothing an organisation owns
// (the logo, the banner, a provider's webhook). Empty for organisation 1.
func (h *Handler) orgParam(sep string) string {
	if h.orgID <= 1 {
		return ""
	}
	return sep + "o=" + strconv.FormatInt(h.orgID, 10)
}

// nameAvailable claims a public name, answering the request itself when it cannot. Call it
// before opening a transaction: the registry reads other organisations' databases.
func (h *Handler) nameAvailable(w http.ResponseWriter, r *http.Request, kind, name, taken string) bool {
	if h.names == nil {
		return true
	}
	ok, err := h.names.Claim(r.Context(), kind, name)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "public name: claim", "kind", kind, "error", err)
		h.writeError(w, http.StatusServiceUnavailable, "could not check that address, please try again")
		return false
	}
	if !ok {
		h.writeError(w, http.StatusConflict, taken)
		return false
	}
	return true
}

// Credential is something a request carries that belongs to exactly one organisation.
type Credential int

const (
	CredSession       Credential = iota // the session cookie's value
	CredAPIToken                        // an API key or an MCP access token
	CredOAuthRefresh                    // an MCP refresh token
	CredOAuthCode                       // an MCP authorization code
	CredManage                          // a booking's manage token
	CredPersonalLink                    // a personal booking link's token
	CredApproval                        // an emailed approval's token
	CredInvite                          // an invitation token
	CredMagicLink                       // a sign-in link token
	CredPasswordReset                   // a password reset token
	CredBookingID                       // a booking id
	CredUserID                          // a user id
	CredEmail                           // the email address of a user who can sign in
	CredCalendarState                   // a calendar connection's OAuth state
	CredZoomState                       // a Zoom connection's OAuth state
	CredRoomToken                       // a signed video room token
	CredTelegram                        // the secret a Telegram delivery carries
)

// Owns reports whether this organisation issued the value. It routes a request and nothing
// more: the handler that then serves it authenticates it again, so a wrong answer can
// only send a request to a database where it is refused.
func (h *Handler) Owns(ctx context.Context, kind Credential, value string) bool {
	if value == "" {
		return false
	}
	exists := func(query string, args ...any) bool {
		var one int
		return h.db.QueryRowContext(ctx, query, args...).Scan(&one) == nil
	}
	hashed := hashAPIKey(value)
	switch kind {
	case CredSession:
		return exists(`SELECT 1 FROM sessions WHERE id = ?`, value)
	case CredAPIToken:
		return exists(`SELECT 1 FROM oauth_access_tokens WHERE token_hash = ? UNION ALL SELECT 1 FROM api_keys WHERE key_hash = ?`, hashed, hashed)
	case CredOAuthRefresh:
		return exists(`SELECT 1 FROM oauth_access_tokens WHERE refresh_hash = ?`, hashed)
	case CredOAuthCode:
		return exists(`SELECT 1 FROM oauth_auth_codes WHERE code_hash = ?`, hashed)
	case CredManage:
		_, err := h.bookingSvc.ValidateManageToken(ctx, value)
		return err == nil
	case CredPersonalLink:
		return exists(`SELECT 1 FROM personal_links WHERE token_hash = ?`, hashed)
	case CredApproval:
		return exists(`SELECT 1 FROM owner_email_approvals WHERE token_hash = ?`, hashed)
	case CredInvite:
		return exists(`SELECT 1 FROM invite_tokens WHERE token_hash = ?`, hashed)
	case CredMagicLink:
		return exists(`SELECT 1 FROM magic_link_tokens WHERE token_hash = ?`, hashed)
	case CredPasswordReset:
		return exists(`SELECT 1 FROM password_reset_tokens WHERE token_hash = ?`, hashed)
	case CredBookingID:
		return exists(`SELECT 1 FROM bookings WHERE id = ?`, value)
	case CredUserID:
		return exists(`SELECT 1 FROM users WHERE id = ?`, value)
	case CredEmail:
		return exists(`SELECT 1 FROM users WHERE email = ? AND archived_at IS NULL`, strings.ToLower(strings.TrimSpace(value)))
	case CredCalendarState:
		if svc := h.getCal(); svc != nil && svc.Any() {
			raw, err := svc.Primary().DecryptState(value)
			return err == nil && raw != ""
		}
	case CredZoomState:
		if zc := h.getZoom(); zc != nil {
			id, err := zc.DecryptState(value)
			return err == nil && id != ""
		}
	case CredRoomToken:
		if lk := h.getLiveKit(); lk != nil {
			_, _, _, err := lk.VerifyRoomToken(value)
			return err == nil
		}
	case CredTelegram:
		h.telegramMu.RLock()
		defer h.telegramMu.RUnlock()
		return h.telegramSecret != "" && subtle.ConstantTimeCompare([]byte(h.telegramSecret), []byte(value)) == 1
	}
	return false
}

// OwnsLiveKitWebhook reports whether a video server's delivery is signed for this
// organisation's server.
func (h *Handler) OwnsLiveKitWebhook(authorization string, body []byte) bool {
	lk := h.getLiveKit()
	return lk != nil && lk.VerifyWebhook(authorization, body) == nil
}

// HasPublicName reports whether this organisation uses the name now.
func (h *Handler) HasPublicName(ctx context.Context, kind, name string) (bool, error) {
	query, ok := map[string]string{
		NameEventType: `SELECT COUNT(*) FROM event_types WHERE slug = ?`,
		NamePerson:    `SELECT COUNT(*) FROM users WHERE handle = ?`,
		NameTeam:      `SELECT COUNT(*) FROM teams WHERE slug = ?`,
	}[kind]
	if !ok {
		return false, fmt.Errorf("unknown public name kind %q", kind)
	}
	var n int
	if err := h.db.QueryRowContext(ctx, query, name).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// PublicNameList returns every public name this organisation uses, as (kind, name).
func (h *Handler) PublicNameList(ctx context.Context) ([][2]string, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT 'event', slug FROM event_types
		UNION ALL SELECT 'person', handle FROM users WHERE handle IS NOT NULL AND handle <> ''
		UNION ALL SELECT 'team', slug FROM teams`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var n [2]string
		if err := rows.Scan(&n[0], &n[1]); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ErrAlreadyClaimed means the organisation already has an owner.
var ErrAlreadyClaimed = errors.New("this organisation already has users")

// CreateOwner creates the first user of an empty organisation, as its owner, who signs in
// with an email and password.
func (h *Handler) CreateOwner(ctx context.Context, name, email, password, timezone string) (string, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	name = strings.TrimSpace(name)
	if name == "" || email == "" {
		return "", errors.New("name and email are required")
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return "", errors.New("invalid email address")
	}
	if msg := validatePassword(password); msg != "" {
		return "", errors.New(msg)
	}
	if timezone == "" {
		timezone = "UTC"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return "", errors.New("invalid timezone")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	id := uid.New()
	res, err := h.db.ExecContext(ctx, `
		INSERT INTO users (id, email, name, iana_timezone, is_admin, is_owner, email_login, password_hash)
		SELECT ?, ?, ?, ?, 1, 1, 1, ? WHERE NOT EXISTS (SELECT 1 FROM users)`,
		id, email, name, timezone, string(hash))
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrAlreadyClaimed
	}
	return id, nil
}

// SessionCookieName is the browser session cookie.
const SessionCookieName = sessionCookieName

// OAuthClient is a connector's self-registration (RFC 7591). It is made before anyone has
// signed in, so it holds nothing about a person or an organisation.
type OAuthClient struct {
	ID, Name, RedirectURIs, CreatedAt string
}

// FindOAuthClient returns a registered connector.
func (h *Handler) FindOAuthClient(ctx context.Context, id string) (OAuthClient, bool) {
	c := OAuthClient{ID: id}
	err := h.db.QueryRowContext(ctx,
		`SELECT COALESCE(client_name,''), redirect_uris, created_at FROM oauth_clients WHERE client_id = ?`, id).
		Scan(&c.Name, &c.RedirectURIs, &c.CreatedAt)
	return c, err == nil
}

// AddOAuthClient copies a connector's registration in. An existing one is left alone.
func (h *Handler) AddOAuthClient(ctx context.Context, c OAuthClient) error {
	_, err := h.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO oauth_clients (client_id, client_name, redirect_uris, created_at) VALUES (?, ?, ?, ?)`,
		c.ID, c.Name, c.RedirectURIs, c.CreatedAt)
	return err
}

// Member is a person in this organisation, for the central index.
type Member struct{ Email, Role string }

// Members lists the people who can sign in.
func (h *Handler) Members(ctx context.Context) ([]Member, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT email, CASE WHEN is_owner = 1 THEN 'owner' WHEN is_admin = 1 THEN 'admin' ELSE 'member' END
		FROM users WHERE archived_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.Email, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// sameBrowser reports whether the browser finishing a calendar or Zoom connection is signed
// in as the person who started it, answering the request itself when it is not. The state
// alone is not enough: whoever started could send the provider's consent page to someone
// else and receive that person's account.
func (h *Handler) sameBrowser(w http.ResponseWriter, r *http.Request, userID string) bool {
	if id, _, ok := h.sessionUser(r); ok && id == userID {
		return true
	}
	h.writeError(w, http.StatusForbidden, "sign in to BookMeet in this browser as the person connecting the account, then connect again")
	return false
}
