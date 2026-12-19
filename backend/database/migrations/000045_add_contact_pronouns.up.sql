-- Free-text pronouns ("she/her"), shown next to gender and mapped both ways to the
-- vCard PRONOUNS property (RFC 9554).
--
-- PRONOUNS used to be unmapped, so a value that arrived over CardDAV or a VCF import
-- sits in the hidden vcard_extra blob. As for NOTE in 000034, it is moved into the new
-- column and stripped from vcard_extra: ContactToVCard skips mapped properties found
-- there, so one left behind would no longer be exported and the next push would delete
-- it on the remote. The first value is taken, trimmed and cut to the field's 50
-- characters.
ALTER TABLE contacts ADD COLUMN pronouns TEXT NOT NULL DEFAULT '';

UPDATE contacts
SET pronouns = trim(substr(trim(COALESCE(json_extract(vcard_extra, '$.properties.PRONOUNS[0].Value'), '')), 1, 50))
WHERE vcard_extra IS NOT NULL AND vcard_extra != '' AND json_valid(vcard_extra)
  AND json_type(vcard_extra, '$.properties.PRONOUNS') = 'array';

UPDATE contacts
SET vcard_extra = json_remove(vcard_extra, '$.properties.PRONOUNS')
WHERE vcard_extra IS NOT NULL AND vcard_extra != '' AND json_valid(vcard_extra)
  AND json_type(vcard_extra, '$.properties.PRONOUNS') IS NOT NULL;
