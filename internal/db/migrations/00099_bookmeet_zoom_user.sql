-- +goose Up
-- Zoom's own id for the connected Zoom user. Zoom names this id, and nothing else, when
-- it tells BookMeet that the person removed the app (POST /v1/zoom/deauthorized), so it is
-- how the connection to delete is found. Empty for a connection made before this column.
ALTER TABLE zoom_connections ADD COLUMN zoom_user_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_zoom_connections_zoom_user ON zoom_connections(zoom_user_id) WHERE zoom_user_id != '';

-- +goose Down
DROP INDEX IF EXISTS idx_zoom_connections_zoom_user;
