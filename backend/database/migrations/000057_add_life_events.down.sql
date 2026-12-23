-- Restores contacts.anniversary from each contact's earliest "Anniversary" event.
-- Every other life event is lost.
ALTER TABLE contacts ADD COLUMN anniversary TEXT DEFAULT '';

UPDATE contacts
SET anniversary = COALESCE((
    SELECT e.date FROM life_events e
    WHERE e.contact_id = contacts.id AND e.type = 'Anniversary'
      AND (e.deleted_at IS NULL OR contacts.deleted_at IS NOT NULL)
    ORDER BY e.id LIMIT 1), '');

-- A contact without such an event may still have an anniversary in its vCard.
UPDATE contacts
SET anniversary = json_extract(vcard_extra, '$.properties.ANNIVERSARY[0].Value')
WHERE anniversary = '' AND json_valid(vcard_extra)
  AND date(replace(json_extract(vcard_extra, '$.properties.ANNIVERSARY[0].Value'), '--', '2000-'))
      = replace(json_extract(vcard_extra, '$.properties.ANNIVERSARY[0].Value'), '--', '2000-');

-- The column is mapped to ANNIVERSARY again, so the unmapped copy would be emitted twice.
UPDATE contacts
SET vcard_extra = json_remove(vcard_extra, '$.properties.ANNIVERSARY')
WHERE json_valid(vcard_extra) AND json_type(vcard_extra, '$.properties.ANNIVERSARY') IS NOT NULL;

DROP TABLE IF EXISTS life_events;
