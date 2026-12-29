-- A group of contacts that a CardDAV client keeps in the address book (a "list"
-- in Apple Contacts): a vCard of its own, KIND:group or X-ADDRESSBOOKSERVER-KIND:group,
-- that names its members by their UIDs. Meerkat has no groups of this kind, so the
-- card is kept as the client wrote it and handed back to the clients; it is not a
-- contact. name is the resource's name in the address book.
CREATE TABLE IF NOT EXISTS carddav_groups (
    id         INTEGER  PRIMARY KEY AUTOINCREMENT,
    created_at DATETIME,
    updated_at DATETIME,
    user_id    INTEGER  NOT NULL,
    name       TEXT     NOT NULL,
    card       TEXT     NOT NULL,
    etag       TEXT     NOT NULL DEFAULT '',
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_carddav_groups_user_name ON carddav_groups(user_id, name);
