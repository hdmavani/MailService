-- Each account's signature for each address it sends as, added when it
-- writes or replies from that address. Private to the account, like its
-- contacts. address is lowercase; html is what the dashboard's editor wrote.
CREATE TABLE IF NOT EXISTS signatures (
    user_id TEXT NOT NULL,
    address TEXT NOT NULL,
    html TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, address)
);
