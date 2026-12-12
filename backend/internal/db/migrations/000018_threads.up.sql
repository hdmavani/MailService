-- Conversations. thread_id groups a message with the ones it replies to and
-- the ones that reply to it, found through Message-ID, In-Reply-To and
-- References; '' until maild assigns one (at startup for older mail, read
-- back from the .eml files, so it can always be rebuilt).
ALTER TABLE emails ADD COLUMN thread_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_emails_thread ON emails(thread_id);

-- The Message-IDs each message refers to (In-Reply-To and References, each
-- as "<id>"), so a reply that arrives before its original is still found
-- when the original comes
CREATE TABLE IF NOT EXISTS email_refs (
    email_id TEXT NOT NULL,
    ref TEXT NOT NULL,
    PRIMARY KEY (email_id, ref)
);
CREATE INDEX IF NOT EXISTS idx_email_refs_ref ON email_refs(ref);
