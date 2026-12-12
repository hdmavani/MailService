-- Cloudflare API tokens an admin saved for setting up domains. Each token is
-- encrypted with AES-256-GCM under cloudflare.token_key from the config (not
-- stored here), bound to its row id. Only a hint of it is ever shown.
CREATE TABLE IF NOT EXISTS cloudflare_tokens (
    id TEXT PRIMARY KEY,
    label TEXT NOT NULL,
    hint TEXT NOT NULL,                -- last characters, to tell tokens apart
    sealed TEXT NOT NULL,              -- base64(nonce || ciphertext)
    created_by TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    last_used_at TIMESTAMP
);
