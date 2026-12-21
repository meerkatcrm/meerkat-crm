-- A user's connection to an Immich server: its people give contacts their photos
-- and birthdays. The API key is stored encrypted.
CREATE TABLE IF NOT EXISTS immich_connections (
    id                INTEGER  PRIMARY KEY AUTOINCREMENT,
    created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
    user_id           INTEGER  NOT NULL UNIQUE,
    base_url          TEXT     NOT NULL,
    web_url           TEXT     NOT NULL DEFAULT '',
    api_key_encrypted TEXT     NOT NULL,
    push_birthdays    BOOLEAN  NOT NULL DEFAULT 0,
    last_synced_at    DATETIME,
    last_sync_error   TEXT     NOT NULL DEFAULT '',
    last_sync_stats   TEXT     NOT NULL DEFAULT '',
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

-- The Immich person a contact is linked to ('' = none).
ALTER TABLE contacts ADD COLUMN immich_person_id TEXT NOT NULL DEFAULT '';
