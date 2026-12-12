-- An account's own marks on the mail it reads, so it can find a message
-- again. They belong to the account that set them: someone else who reads the
-- same message (an admin) has their own favorites and tags and never sees these.

-- Favorites: messages an account starred
CREATE TABLE IF NOT EXISTS email_favorites (
    user_id TEXT NOT NULL,
    email_id TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, email_id)
);
CREATE INDEX IF NOT EXISTS idx_email_favorites_email ON email_favorites(email_id);

-- Tags: names an account makes up ("Invoices", "Travel") to put on messages.
-- color is one of a fixed set of names the dashboard knows how to draw.
CREATE TABLE IF NOT EXISTS tags (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL COLLATE NOCASE,
    color TEXT NOT NULL DEFAULT 'gray',
    created_at TIMESTAMP NOT NULL,
    UNIQUE (user_id, name)
);

-- Which messages carry which tag
CREATE TABLE IF NOT EXISTS email_tags (
    tag_id TEXT NOT NULL,
    email_id TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (tag_id, email_id)
);
CREATE INDEX IF NOT EXISTS idx_email_tags_email ON email_tags(email_id);
