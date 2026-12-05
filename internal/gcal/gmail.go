package gcal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// Sending from the owner's own Gmail. A separate grant from the calendar connection, with
// Gmail's send-only permission: BookMeet can send as the owner and can read nothing.

// GmailSendScope is the only Gmail permission BookMeet ever asks for.
const GmailSendScope = "https://www.googleapis.com/auth/gmail.send"

// ErrGmailNotGranted: the person finished Google's page without allowing sending.
var ErrGmailNotGranted = errors.New("gcal: sending was not allowed")

// ErrGmailNotConnected: this user has no Gmail connected for sending.
var ErrGmailNotConnected = errors.New("gcal: no Gmail connected for sending")

func (c *Client) gmailConfig() *oauth2.Config {
	cp := *c.config
	cp.Scopes = []string{GmailSendScope, "openid", "email"}
	return &cp
}

// GmailAuthURL is Google's consent page for the send-only permission.
func (c *Client) GmailAuthURL(state string) string {
	return c.gmailConfig().AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce)
}

// GmailExchange finishes the consent and keeps the grant for userID. It returns the Gmail
// address that will send.
func (c *Client) GmailExchange(ctx context.Context, userID, code string) (string, error) {
	tok, err := c.gmailConfig().Exchange(ctx, code)
	if err != nil {
		return "", fmt.Errorf("gcal: gmail token exchange: %w", err)
	}
	if granted, _ := tok.Extra("scope").(string); !strings.Contains(" "+granted+" ", " "+GmailSendScope+" ") {
		return "", ErrGmailNotGranted
	}
	if tok.RefreshToken == "" {
		return "", fmt.Errorf("gcal: gmail: Google returned no refresh token")
	}
	raw, _ := tok.Extra("id_token").(string)
	email := emailFromIDToken(raw)
	if email == "" {
		return "", fmt.Errorf("gcal: gmail: Google did not say which address was connected")
	}
	enc, err := c.encrypt([]byte(tok.RefreshToken))
	if err != nil {
		return "", err
	}
	_, err = c.db.ExecContext(ctx, `
		INSERT INTO gmail_senders (user_id, email, refresh_token_enc, connected_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET email = excluded.email, refresh_token_enc = excluded.refresh_token_enc,
			connected_at = excluded.connected_at, last_error = '', last_error_at = ''`,
		userID, email, enc, time.Now().UTC().Format(time.RFC3339))
	return email, err
}

// emailFromIDToken reads the address from the ID token Google's token endpoint returned.
// The token came straight from Google over TLS, so its signature is not checked again.
func emailFromIDToken(tok string) string {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(claims.Email))
}

// GmailSender describes userID's connected Gmail, if any.
type GmailSender struct {
	Email       string
	ConnectedAt string
	LastError   string
	LastErrorAt string
}

// GmailSenderOf returns userID's connected Gmail; nil when none is connected.
func (c *Client) GmailSenderOf(ctx context.Context, userID string) (*GmailSender, error) {
	var s GmailSender
	err := c.db.QueryRowContext(ctx,
		`SELECT email, connected_at, last_error, last_error_at FROM gmail_senders WHERE user_id = ?`, userID).
		Scan(&s.Email, &s.ConnectedAt, &s.LastError, &s.LastErrorAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// GmailDisconnect forgets userID's Gmail grant. The grant at Google is left alone:
// revoking it there would also end the same person's calendar connection.
func (c *Client) GmailDisconnect(ctx context.Context, userID string) error {
	_, err := c.db.ExecContext(ctx, `DELETE FROM gmail_senders WHERE user_id = ?`, userID)
	return err
}

// GmailSend sends one complete RFC 5322 message as userID's connected Gmail.
func (c *Client) GmailSend(ctx context.Context, userID string, raw []byte) error {
	var refreshEnc string
	err := c.db.QueryRowContext(ctx, `SELECT refresh_token_enc FROM gmail_senders WHERE user_id = ?`, userID).Scan(&refreshEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGmailNotConnected
	}
	if err != nil {
		return err
	}
	err = c.gmailSend(ctx, refreshEnc, raw)
	note, at := "", ""
	if err != nil {
		note, at = gmailErrorNote(err), time.Now().UTC().Format(time.RFC3339)
	}
	_, _ = c.db.ExecContext(ctx, `UPDATE gmail_senders SET last_error = ?, last_error_at = ? WHERE user_id = ? AND (last_error <> ? OR ? = '')`,
		note, at, userID, note, note)
	return err
}

// gmailErrorNote is what the owner is shown: the kind of failure, never Google's text.
func gmailErrorNote(err error) string {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return "reconnect" // the grant ended: revoked, expired or never refreshed
	}
	var he *gmailHTTPError
	if errors.As(err, &he) && (he.status == http.StatusUnauthorized || he.status == http.StatusForbidden) {
		return "reconnect"
	}
	return "failed"
}

type gmailHTTPError struct{ status int }

func (e *gmailHTTPError) Error() string { return fmt.Sprintf("gcal: gmail send: status %d", e.status) }

func (c *Client) gmailSend(ctx context.Context, refreshEnc string, raw []byte) error {
	refresh, err := c.decrypt(refreshEnc)
	if err != nil {
		return fmt.Errorf("gcal: gmail: decrypt token: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	hc := oauth2.NewClient(ctx, c.gmailConfig().TokenSource(ctx, &oauth2.Token{RefreshToken: string(refresh)}))
	body, _ := json.Marshal(map[string]string{"raw": base64.URLEncoding.EncodeToString(raw)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.gmailBase+"/users/me/messages/send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode/100 != 2 {
		return &gmailHTTPError{status: resp.StatusCode}
	}
	return nil
}

// SetGmailEndpointsForTest points the token exchange and Gmail's API at a test server.
func (c *Client) SetGmailEndpointsForTest(tokenURL, gmailBase string) {
	c.config.Endpoint.TokenURL = tokenURL
	c.gmailBase = gmailBase
}
