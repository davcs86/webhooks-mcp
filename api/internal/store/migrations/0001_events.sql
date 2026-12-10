CREATE TABLE events (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id TEXT NOT NULL UNIQUE,
    event_name TEXT NOT NULL,
    payload TEXT NOT NULL,
    payload_bytes INTEGER NOT NULL,
    received_at TEXT NOT NULL,
    source_ip TEXT,
    idempotency_key TEXT,
    UNIQUE (event_name, idempotency_key)
) STRICT;
CREATE INDEX events_name_seq ON events (event_name, seq);
CREATE INDEX events_received ON events (received_at);
CREATE TABLE minted_urls (
    event_name TEXT PRIMARY KEY,
    label TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
) STRICT;
