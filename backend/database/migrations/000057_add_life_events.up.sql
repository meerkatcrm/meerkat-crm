-- Life events: dated entries on a contact's timeline (anniversary, wedding, graduation,
-- or any type the user writes). They replace the single contacts.anniversary column.
CREATE TABLE IF NOT EXISTS life_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME,
    user_id INTEGER NOT NULL,
    contact_id INTEGER NOT NULL,
    type TEXT NOT NULL,
    date TEXT NOT NULL, -- YYYY-MM-DD, or --MM-DD when the year is unknown
    note TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_life_events_contact_id ON life_events(contact_id);
CREATE INDEX IF NOT EXISTS idx_life_events_user_id ON life_events(user_id);

-- Every anniversary becomes an "Anniversary" event. One of a contact in the trash is
-- deleted at the contact's own time, so restoring the contact restores it too.
INSERT INTO life_events (created_at, updated_at, deleted_at, user_id, contact_id, type, date)
SELECT CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, deleted_at, user_id, id, 'Anniversary', anniversary
FROM contacts
WHERE COALESCE(anniversary, '') != '';

-- The vCard keeps its ANNIVERSARY: it moves to the unmapped properties, which are
-- served as they are stored. The cards Meerkat serves stay the same, so address book
-- clients and two-way sync see no change. Only dates the card carried before (ones on
-- a day that exists) move; updated_at is left alone on purpose.
UPDATE contacts
SET vcard_extra = json_set(
    CASE WHEN json_valid(vcard_extra) AND json_type(vcard_extra, '$.properties') = 'object'
         THEN vcard_extra ELSE '{"properties":{}}' END,
    '$.properties.ANNIVERSARY',
    json_array(json_object('Group', '', 'Params', json('null'), 'Value', anniversary)))
WHERE anniversary != ''
  AND date(replace(anniversary, '--', '2000-')) = replace(anniversary, '--', '2000-');

ALTER TABLE contacts DROP COLUMN anniversary;
