-- Saved proxies. Passwords are stored in plaintext like environment
-- variables; they are protected by the PIN session and file permissions.
-- The global default lives in settings under default_proxy_id.

CREATE TABLE proxies (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    url        TEXT NOT NULL,
    username   TEXT NOT NULL DEFAULT '',
    password   TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- Display label of the proxy a run actually used: a proxy name, "direct" or "env".
ALTER TABLE history ADD COLUMN proxy TEXT NOT NULL DEFAULT '';
