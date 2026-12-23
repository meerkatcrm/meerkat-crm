-- A gift: an idea for one, or one that was given to or received from its contacts.
-- date is "", YYYY, YYYY-MM or YYYY-MM-DD.
CREATE TABLE IF NOT EXISTS gifts (
    id          INTEGER  PRIMARY KEY AUTOINCREMENT,
    created_at  DATETIME,
    updated_at  DATETIME,
    deleted_at  DATETIME,
    user_id     INTEGER  NOT NULL,
    title       TEXT     NOT NULL,
    description TEXT     NOT NULL DEFAULT '',
    url         TEXT     NOT NULL DEFAULT '',
    status      TEXT     NOT NULL DEFAULT 'idea',
    date        TEXT     NOT NULL DEFAULT '',
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_gifts_user_id ON gifts(user_id);
CREATE INDEX IF NOT EXISTS idx_gifts_deleted_at ON gifts(deleted_at);

CREATE TABLE IF NOT EXISTS gift_contacts (
    gift_id    INTEGER NOT NULL,
    contact_id INTEGER NOT NULL,
    PRIMARY KEY (gift_id, contact_id),
    FOREIGN KEY (gift_id) REFERENCES gifts(id) ON DELETE CASCADE,
    FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_gift_contacts_contact_id ON gift_contacts(contact_id);
