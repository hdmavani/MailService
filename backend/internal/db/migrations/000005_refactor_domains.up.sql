-- Refactor domains table to use UUID PK and update schema

PRAGMA foreign_keys=OFF;

-- 1. Rename column in existing table to update FK references in 'emails' table automatically
-- This ensures 'emails' will reference 'domains(name)' instead of 'domains(domain)'
ALTER TABLE domains RENAME COLUMN domain TO name;

-- 2. Create new domains table
CREATE TABLE domains_new (
    id TEXT PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    hmac_secret TEXT NOT NULL DEFAULT '',
    outbound_provider TEXT NOT NULL DEFAULT 'smtp', -- smtp, resend, brevo
    outbound_config TEXT NOT NULL DEFAULT '{}',     -- JSON
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMP
);

-- 3. Copy data and generate UUIDs
INSERT INTO domains_new (id, name, hmac_secret, outbound_provider, outbound_config, created_at)
SELECT
    -- Generate Version 4 UUID
    lower(hex(randomblob(4))) || '-' || lower(hex(randomblob(2))) || '-4' || substr(lower(hex(randomblob(2))),2) || '-' || substr('89ab',abs(random()) % 4 + 1, 1) || substr(lower(hex(randomblob(2))),2) || '-' || lower(hex(randomblob(6))),
    name,
    hmac_secret,
    COALESCE(json_extract(sender_config, '$.provider'), 'smtp'),
    sender_config,
    created_at
FROM domains;

-- 4. Drop old table and rename new one
DROP TABLE domains;
ALTER TABLE domains_new RENAME TO domains;

PRAGMA foreign_keys=ON;
