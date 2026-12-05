-- +goose Up
-- An owner's own Gmail, connected to send their guests' emails from their address. The
-- token carries Gmail's send-only permission; no mail is ever read. One per user.
CREATE TABLE gmail_senders (
    user_id           TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    email             TEXT NOT NULL,
    refresh_token_enc TEXT NOT NULL,
    connected_at      TEXT NOT NULL,
    last_error        TEXT NOT NULL DEFAULT '',
    last_error_at     TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE gmail_senders;
