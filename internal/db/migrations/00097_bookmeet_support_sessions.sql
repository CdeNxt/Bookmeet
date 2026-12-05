-- +goose Up
-- A session the service operator started as someone else ("Sign in as"), for setup and
-- triage. support_by is the operator's email; empty for every ordinary session.
ALTER TABLE sessions ADD COLUMN support_by TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN support_org TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sessions DROP COLUMN support_org;
ALTER TABLE sessions DROP COLUMN support_by;
