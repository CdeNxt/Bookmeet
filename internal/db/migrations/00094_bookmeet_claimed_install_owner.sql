-- +goose Up
-- Installations claimed through the sign-up page before this fix have admins but no owner
-- (Claim set is_admin only). Give them one, as 00018 did on upgrade: the earliest active
-- admin, else the earliest active user. Does nothing where an owner already exists.
UPDATE users SET is_owner = 1, is_admin = 1
WHERE NOT EXISTS (SELECT 1 FROM users WHERE is_owner = 1)
  AND id = (
    SELECT id FROM users WHERE archived_at IS NULL
    ORDER BY is_admin DESC, created_at ASC, id ASC LIMIT 1
  );

-- +goose Down
-- Keeps the owner: removing it would lock the installation out of owner-only pages.
SELECT 1;
