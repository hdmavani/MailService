-- Multi-user support: subscription plans, account status, and per-account
-- ownership of domains and mail. Every plan limit uses 0 to mean "unlimited".

CREATE TABLE IF NOT EXISTS plans (
    id TEXT PRIMARY KEY,                          -- slug, e.g. 'pro'
    name TEXT NOT NULL,
    price_cents INTEGER NOT NULL DEFAULT 0,       -- monthly list price
    max_domains INTEGER NOT NULL DEFAULT 0,
    max_storage_mb INTEGER NOT NULL DEFAULT 0,
    max_monthly_sends INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO plans (id, name, price_cents, max_domains, max_storage_mb, max_monthly_sends) VALUES
    ('free',      'Free',      0,    1,  500,   100),
    ('starter',   'Starter',   900,  3,  5120,  2000),
    ('pro',       'Pro',       2900, 10, 25600, 20000),
    ('unlimited', 'Unlimited', 0,    0,  0,     0);

ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN status TEXT NOT NULL DEFAULT 'active';   -- active | suspended
ALTER TABLE users ADD COLUMN plan_id TEXT NOT NULL DEFAULT 'free';
ALTER TABLE users ADD COLUMN last_login_at TIMESTAMP;

-- Accounts that existed before multi-user support were operators: keep them unrestricted.
UPDATE users SET plan_id = 'unlimited';

ALTER TABLE domains ADD COLUMN owner_id TEXT NOT NULL DEFAULT '';
ALTER TABLE emails ADD COLUMN owner_id TEXT NOT NULL DEFAULT '';

-- Everything stored so far belonged to the single operator tenant. Hand it to
-- the oldest admin so their mailbox looks exactly as it did before.
UPDATE domains SET owner_id = COALESCE((SELECT id FROM users WHERE role = 'admin' ORDER BY created_at LIMIT 1), '');
UPDATE emails SET owner_id = COALESCE((SELECT id FROM users WHERE role = 'admin' ORDER BY created_at LIMIT 1), '');

CREATE INDEX IF NOT EXISTS idx_domains_owner ON domains(owner_id);
CREATE INDEX IF NOT EXISTS idx_emails_owner ON emails(owner_id, received_at DESC);

-- Monthly send counters. Kept apart from the emails table so that deleting
-- sent mail can't be used to reset a plan's sending limit.
CREATE TABLE IF NOT EXISTS usage_monthly (
    user_id TEXT NOT NULL,
    period TEXT NOT NULL,                         -- YYYY-MM (UTC)
    sends INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, period)
);
