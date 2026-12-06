-- +goose Up
-- Which bookings a person chose to see on the Bookings page ("upcoming,past"), remembered
-- for them so their phone and laptop show the same list. Empty means they have not chosen,
-- and the page shows its usual view (upcoming).
ALTER TABLE users ADD COLUMN bookings_view TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN bookings_view;
