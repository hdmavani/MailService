-- Outgoing mail waiting to go out: undo send (a few seconds) and scheduled
-- send. send_at is a Unix time; 0 for everything else. A message waiting is
-- stored under "sent" like any other, and maild delivers it once send_at has
-- passed (or it is cancelled, which makes it a draft).
ALTER TABLE emails ADD COLUMN send_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_emails_send_at ON emails(send_at) WHERE send_at > 0;
