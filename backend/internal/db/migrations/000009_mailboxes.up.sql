-- Per-mailbox accounts. An admin assigns addresses (alice@example.com) to
-- users; each user reads the mail of their own addresses, and admins read
-- everything. Domains are managed by admins only, and plans are gone.

CREATE TABLE IF NOT EXISTS mailboxes (
    address TEXT PRIMARY KEY,                     -- lowercase, local@domain
    user_id TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_mailboxes_user ON mailboxes(user_id);

-- Customers who owned a domain keep the addresses that have received mail
-- there, so their inbox looks the same after the upgrade. Admins need no
-- mailboxes: they see every message anyway.
INSERT OR IGNORE INTO mailboxes (address, user_id)
SELECT DISTINCT lower(e.mailbox), d.owner_id
FROM emails e
JOIN domains d ON d.name = e.domain AND d.deleted_at IS NULL
JOIN users u ON u.id = d.owner_id AND u.role = 'user'
WHERE e.mailbox LIKE '%_@_%';

-- Domains no longer belong to an account
DROP INDEX IF EXISTS idx_domains_owner;
ALTER TABLE domains DROP COLUMN owner_id;

-- Plans, quotas and send counters are removed
DROP TABLE IF EXISTS plans;
DROP TABLE IF EXISTS usage_monthly;
ALTER TABLE users DROP COLUMN plan_id;
