-- A sign-in or verification code found in an arriving message (see
-- parser.FindCode), shown with a copy button; '' when there is none.
-- Older mail keeps ''.
ALTER TABLE emails ADD COLUMN code TEXT NOT NULL DEFAULT '';

-- The server-wide block list admins keep: arriving mail whose sender,
-- subject or body contains one of these values goes under Spam for every
-- reader. Nothing is dropped.
CREATE TABLE IF NOT EXISTS server_blocks (
    id TEXT PRIMARY KEY,
    field TEXT NOT NULL,  -- from, subject or body
    value TEXT NOT NULL,  -- lowercase
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_server_blocks_value ON server_blocks(field, value);
