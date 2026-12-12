-- Two-step sign-in with an authenticator app. totp_secret is set once the
-- account confirms a code (encrypted with cloudflare.token_key when set, like
-- domain secrets); totp_pending holds a new secret until then. totp_last_step
-- is the newest 30-second step whose code was used, so each code works once.
ALTER TABLE users ADD COLUMN totp_secret TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_pending TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_last_step INTEGER NOT NULL DEFAULT 0;

-- One-time recovery codes for when the phone is lost, stored as SHA-256
-- hashes; a code is deleted when it is used
CREATE TABLE IF NOT EXISTS recovery_codes (
    user_id TEXT NOT NULL,
    code_hash TEXT NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);
