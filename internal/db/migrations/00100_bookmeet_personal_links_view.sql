-- +goose Up
-- Which personal links a person chose to see on the Personal links page ("open,booked"),
-- remembered for them so their phone and laptop show the same list. Empty means they have
-- not chosen, and the page shows its usual view.
ALTER TABLE users ADD COLUMN personal_links_view TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN personal_links_view;
