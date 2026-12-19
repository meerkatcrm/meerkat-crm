-- A user's subscribable calendar feed (birthdays and reminders). Only the hash of
-- the token in its URL is stored. last_fetched_at is written at most once a minute.
CREATE TABLE IF NOT EXISTS ics_feeds (
    id              INTEGER  PRIMARY KEY AUTOINCREMENT,
    created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
    user_id         INTEGER  NOT NULL UNIQUE,
    token_hash      TEXT     NOT NULL UNIQUE,
    last_fetched_at DATETIME,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
