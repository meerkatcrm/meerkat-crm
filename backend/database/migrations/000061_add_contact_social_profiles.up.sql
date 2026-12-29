-- Social network profiles (LinkedIn, GitHub, ...) as a list of {type, value}, like urls and
-- impps: type is the service in lower case, value the profile, usually its web address.
-- Mapped both ways to the vCard property X-SOCIALPROFILE, which Nextcloud and Apple write,
-- and read from SOCIALPROFILE (RFC 9554) too.
--
-- Both used to be unmapped, so a profile that arrived over CardDAV or a VCF import sits in
-- the hidden vcard_extra blob. As for PRONOUNS in 000045, they are moved into the new column
-- and stripped from vcard_extra: ContactToVCard skips mapped properties found there, so one
-- left behind would no longer be exported and the next push would delete it on the remote.
-- The service is SERVICE-TYPE or else the first TYPE that names one (PREF, HOME, WORK and
-- OTHER name none), as the CardDAV reader takes it; a profile without a value takes
-- Apple's X-USER.
ALTER TABLE contacts ADD COLUMN social_profiles TEXT DEFAULT '[]';

UPDATE contacts
SET social_profiles = (
  SELECT json_group_array(json_object('type', type, 'value', value)) FROM (
    SELECT
      lower(trim(COALESCE(json_extract(j.value, '$.Params."SERVICE-TYPE"[0]'), (SELECT t.value FROM json_each(j.value, '$.Params.TYPE') AS t
          WHERE upper(trim(t.value)) NOT IN ('', 'PREF', 'HOME', 'WORK', 'OTHER') ORDER BY t.key LIMIT 1), ''))) AS type,
      trim(COALESCE(NULLIF(trim(COALESCE(json_extract(j.value, '$.Value'), '')), ''), json_extract(j.value, '$.Params."X-USER"[0]'), '')) AS value
    FROM (
      SELECT value FROM json_each(vcard_extra, '$.properties."X-SOCIALPROFILE"')
      UNION ALL
      SELECT value FROM json_each(vcard_extra, '$.properties.SOCIALPROFILE')
    ) AS j
  ) WHERE value != ''
)
WHERE vcard_extra IS NOT NULL AND vcard_extra != '' AND json_valid(vcard_extra)
  AND (json_type(vcard_extra, '$.properties."X-SOCIALPROFILE"') = 'array'
    OR json_type(vcard_extra, '$.properties.SOCIALPROFILE') = 'array');

UPDATE contacts
SET vcard_extra = json_remove(vcard_extra, '$.properties."X-SOCIALPROFILE"', '$.properties.SOCIALPROFILE')
WHERE vcard_extra IS NOT NULL AND vcard_extra != '' AND json_valid(vcard_extra)
  AND (json_type(vcard_extra, '$.properties."X-SOCIALPROFILE"') IS NOT NULL
    OR json_type(vcard_extra, '$.properties.SOCIALPROFILE') IS NOT NULL);
