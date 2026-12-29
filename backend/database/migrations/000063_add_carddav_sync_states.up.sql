-- What a user's CardDAV address book held when the server gave out a sync token
-- (RFC 6578): state is a JSON object, resource name to ETag. A client that comes
-- back with the token is told what changed since, and which cards are gone. Apple
-- Contacts learns of a deleted contact in no other way. Old states are pruned.
CREATE TABLE IF NOT EXISTS carddav_sync_states (
    id      INTEGER  PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER  NOT NULL,
    token   TEXT     NOT NULL,
    state   TEXT     NOT NULL,
    used_at DATETIME NOT NULL,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_carddav_sync_states_user_token ON carddav_sync_states(user_id, token);
