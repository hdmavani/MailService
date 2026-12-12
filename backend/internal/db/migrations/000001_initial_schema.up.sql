-- Initial schema for email storage system

CREATE TABLE IF NOT EXISTS domains (
    domain TEXT PRIMARY KEY,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS emails (
    id TEXT PRIMARY KEY,                       -- UUID
    domain TEXT NOT NULL,
    mailbox TEXT NOT NULL,                     -- user@domain.com
    message_id TEXT,                           -- RFC-822 Message-ID
    sender TEXT,                               -- From header
    recipients TEXT,                           -- To/Cc headers (JSON array)
    subject TEXT,
    received_at TIMESTAMP NOT NULL,
    file_path TEXT NOT NULL,                   -- Relative path to .eml
    size_bytes INTEGER,
    flags TEXT DEFAULT '[]',                   -- JSON array: ["read", "starred", "deleted"]
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (domain) REFERENCES domains(domain)
);

-- Indexes for efficient queries
CREATE INDEX IF NOT EXISTS idx_emails_domain_mailbox ON emails(domain, mailbox);
CREATE INDEX IF NOT EXISTS idx_emails_received_at ON emails(received_at DESC);
CREATE INDEX IF NOT EXISTS idx_emails_flags ON emails(flags);
CREATE INDEX IF NOT EXISTS idx_emails_message_id ON emails(message_id);
