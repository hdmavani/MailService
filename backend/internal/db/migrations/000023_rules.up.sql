-- Each account's own rules for arriving mail: which messages (conditions)
-- and what happens to them (actions), tried in position order
CREATE TABLE IF NOT EXISTS rules (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    position INTEGER NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    match_all INTEGER NOT NULL DEFAULT 1,
    conditions TEXT NOT NULL, -- JSON array of {field, op, value}
    actions TEXT NOT NULL,    -- JSON object: folder, read, favorite, tag_id, stop
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rules_user ON rules(user_id, position);
