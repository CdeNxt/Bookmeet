-- +goose Up
-- What the owner hears about their personal links (spec step 4): "no times left" on by
-- default, "ran out without a booking" off by default. At most one notice per link.
ALTER TABLE users ADD COLUMN notify_link_empty INTEGER NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN notify_link_ran_out INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE users DROP COLUMN notify_link_ran_out;
ALTER TABLE users DROP COLUMN notify_link_empty;
