-- Agent access tokens: long-lived credentials a user creates so an agent
-- harness (an MCP client, a script) can read or send their mail without the
-- account password. Only a SHA-256 hash of each token is stored; the token
-- itself is shown once, when it is created.
CREATE TABLE IF NOT EXISTS api_tokens (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,   -- hex SHA-256 of the full token
    token_hint TEXT NOT NULL,          -- first characters, to tell tokens apart
    scopes TEXT NOT NULL,              -- space-separated, e.g. "mail:read mail:draft"
    created_at TIMESTAMP NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    last_used_at TIMESTAMP,
    last_used_ip TEXT NOT NULL DEFAULT '',
    revoked_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_api_tokens_user ON api_tokens(user_id);
