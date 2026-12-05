-- +goose Up
-- A personal link can offer every active meeting type instead of one: the guest picks the
-- type, then a time inside the link's windows. Links made before this keep their one type.
-- event_type_id stays set on every link (it is what the owner's offer was checked against).
ALTER TABLE personal_links ADD COLUMN all_types INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE personal_links DROP COLUMN all_types;
