-- +goose Up
-- Per-person switches for BookMeet's major features (internal/featureflag). The list of
-- flags lives in the code; a row here only overrides it. user_id NULL is the "everyone"
-- switch, the one install-wide row per flag; only it may be the kill switch (forced_off).
-- A flag only withholds a feature: it is never a permission.
CREATE TABLE feature_flag_overrides (
    flag       TEXT NOT NULL,
    user_id    TEXT REFERENCES users(id) ON DELETE CASCADE,
    state      TEXT NOT NULL CHECK (state IN ('on','off','forced_off')),
    set_by     TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    CHECK (state <> 'forced_off' OR user_id IS NULL)
);
CREATE UNIQUE INDEX idx_feature_flag_overrides_person ON feature_flag_overrides(flag, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX idx_feature_flag_overrides_everyone ON feature_flag_overrides(flag) WHERE user_id IS NULL;
CREATE INDEX idx_feature_flag_overrides_user ON feature_flag_overrides(user_id);

-- +goose Down
DROP TABLE feature_flag_overrides;
