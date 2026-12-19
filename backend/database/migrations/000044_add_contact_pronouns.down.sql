-- Hand the pronouns back to vcard_extra as a PRONOUNS property before the column goes,
-- as 000034 does for NOTE, so the previous release keeps them on the card.
UPDATE contacts
SET vcard_extra = json_set(
  CASE
    WHEN vcard_extra IS NULL OR vcard_extra = '' OR NOT json_valid(vcard_extra) THEN '{"properties":{}}'
    WHEN json_type(vcard_extra, '$.properties') = 'object' THEN vcard_extra
    ELSE json_set(vcard_extra, '$.properties', json('{}'))
  END,
  '$.properties.PRONOUNS', json_array(json_object('Value', pronouns)))
WHERE pronouns != '';

ALTER TABLE contacts DROP COLUMN pronouns;
