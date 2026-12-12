-- Full-text search over each message's headers and body. email_fts keeps
-- only the index, not the text: the .eml files stay the source of truth, and
-- maild fills it from them in the background (internal/search).
CREATE TABLE IF NOT EXISTS email_index (
    doc      INTEGER PRIMARY KEY, -- the message's rowid in email_fts
    email_id TEXT NOT NULL UNIQUE
);

CREATE VIRTUAL TABLE IF NOT EXISTS email_fts USING fts5(
    subject, sender, recipients, body,
    content = '', contentless_delete = 1,
    tokenize = 'unicode61 remove_diacritics 2'
);

-- However a message is deleted, its words go with it
CREATE TRIGGER IF NOT EXISTS email_index_cleanup AFTER DELETE ON emails BEGIN
    DELETE FROM email_fts WHERE rowid = (SELECT doc FROM email_index WHERE email_id = old.id);
    DELETE FROM email_index WHERE email_id = old.id;
END;
