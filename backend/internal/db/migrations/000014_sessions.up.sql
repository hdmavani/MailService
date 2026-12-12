-- Dashboard sign-ins. A session lasts until the person signs out (or their
-- password changes); its login token names it ("sid") and is renewed while
-- the dashboard is in use, so an active session never runs out.
CREATE TABLE IF NOT EXISTS sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    last_seen_at TIMESTAMP NOT NULL,
    revoked_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
