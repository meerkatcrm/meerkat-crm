-- Hand the profiles back to vcard_extra as X-SOCIALPROFILE properties before the column
-- goes, as 000045 does for PRONOUNS, so the previous release keeps them on the card.
UPDATE contacts
SET vcard_extra = json_set(
  CASE
    WHEN vcard_extra IS NULL OR vcard_extra = '' OR NOT json_valid(vcard_extra) THEN '{"properties":{}}'
    WHEN json_type(vcard_extra, '$.properties') = 'object' THEN vcard_extra
    ELSE json_set(vcard_extra, '$.properties', json('{}'))
  END,
  '$.properties."X-SOCIALPROFILE"', json((
    SELECT json_group_array(json_object(
      'Value', json_extract(j.value, '$.value'),
      'Params', CASE WHEN COALESCE(json_extract(j.value, '$.type'), '') = '' THEN json('{}')
        ELSE json_object('TYPE', json_array(upper(json_extract(j.value, '$.type')))) END))
    FROM json_each(social_profiles) AS j)))
WHERE json_valid(social_profiles) AND json_type(social_profiles) = 'array' AND json_array_length(social_profiles) > 0;

ALTER TABLE contacts DROP COLUMN social_profiles;
