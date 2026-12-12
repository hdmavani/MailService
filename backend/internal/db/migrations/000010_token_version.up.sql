-- Login tokens carry the account's token_version. Changing a password bumps
-- it, so every token issued before the change stops working at once instead
-- of when it expires. Existing tokens have no version (0) and stay valid
-- until the account's first password change.
ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 0;
