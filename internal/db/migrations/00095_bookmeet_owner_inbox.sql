-- +goose Up
-- The owner's inbox: everything BookMeet has to tell or ask one owner, in one place, whatever
-- way it is delivered (the "Waiting on you" page, whats_waiting in their AI app, Telegram,
-- email). Owned by the user. A decision's state stays where it lives (the guest's held item,
-- the pending approval); an item only points at it. source_key makes each notice land once.
-- title and detail are BookMeet's own words for the owner: never calendar titles and never
-- what a guest typed (that is read from the held item when it is shown).
CREATE TABLE owner_inbox (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('decision','news','housekeeping')),
    topic       TEXT NOT NULL,
    source_key  TEXT NOT NULL,
    link_id     TEXT REFERENCES personal_links(id) ON DELETE CASCADE,
    held_id     INTEGER REFERENCES personal_link_held(id) ON DELETE CASCADE,
    approval_id TEXT REFERENCES owner_email_approvals(id) ON DELETE CASCADE,
    booking_id  TEXT,
    title       TEXT NOT NULL,
    detail      TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    seen_at     TEXT NOT NULL DEFAULT '',
    done_at     TEXT NOT NULL DEFAULT '',
    done_how    TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX idx_owner_inbox_source ON owner_inbox(user_id, source_key);
CREATE INDEX idx_owner_inbox_open ON owner_inbox(user_id, done_at, created_at);

-- +goose Down
DROP TABLE owner_inbox;
