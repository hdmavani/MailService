-- When a message went to the trash (Unix seconds; 0 when it isn't there), so
-- the trash can be emptied of mail older than the retention setting. Mail
-- already in the trash counts from this upgrade.
ALTER TABLE emails ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0;
UPDATE emails SET deleted_at = CAST(strftime('%s', 'now') AS INTEGER) WHERE flags LIKE '%"deleted"%';
CREATE INDEX IF NOT EXISTS idx_emails_deleted_at ON emails(deleted_at) WHERE deleted_at > 0;
