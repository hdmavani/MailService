-- An account's address book: people it writes to, saved once and offered
-- again when composing. Private to the account, like its tags and templates.
-- email is one lowercase address, and an account saves each address once
-- (the unique index also serves listing an account's contacts).
CREATE TABLE IF NOT EXISTS contacts (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    email TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    UNIQUE (user_id, email)
);
