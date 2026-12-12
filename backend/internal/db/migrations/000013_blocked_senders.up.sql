-- Senders an account doesn't want in its inbox. Their mail is still stored,
-- filed under Spam. pattern is a lowercase address ("news@shop.example") or
-- a domain with a leading "@" ("@shop.example", subdomains included).
CREATE TABLE IF NOT EXISTS blocked_senders (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    pattern TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    UNIQUE (user_id, pattern)
);
CREATE INDEX IF NOT EXISTS idx_blocked_senders_user ON blocked_senders(user_id);
