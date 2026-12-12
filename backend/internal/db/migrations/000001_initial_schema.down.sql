-- Rollback initial schema

DROP INDEX IF EXISTS idx_emails_message_id;
DROP INDEX IF EXISTS idx_emails_flags;
DROP INDEX IF EXISTS idx_emails_received_at;
DROP INDEX IF EXISTS idx_emails_domain_mailbox;

DROP TABLE IF EXISTS emails;
DROP TABLE IF EXISTS domains;
