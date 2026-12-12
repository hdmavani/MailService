-- Add hmac_secret to domains table
ALTER TABLE domains ADD COLUMN hmac_secret TEXT NOT NULL DEFAULT '';

-- Create settings table
CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);
