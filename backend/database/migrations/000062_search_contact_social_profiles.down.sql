-- Back to the index of 000049, which does not read social_profiles: 000061's down
-- migration drops that column next, and SQLite refuses while a view reads it. The insert
-- trigger is recreated too, since it must not be left reading a view that is gone.
DROP TRIGGER IF EXISTS contacts_fts_ai;
DROP TRIGGER IF EXISTS contacts_fts_au;
DROP VIEW IF EXISTS contacts_search;

CREATE VIEW contacts_search AS
SELECT c.id, c.firstname, c.lastname, c.nickname, c.email, c.phone,
    (SELECT group_concat(CASE WHEN j.type = 'object' THEN json_extract(j.value, '$.value') END, ' ') FROM json_each(CASE WHEN json_valid(c.emails) AND json_type(c.emails) = 'array' THEN c.emails ELSE '[]' END) AS j) AS emails,
    (SELECT group_concat(CASE WHEN j.type = 'object' THEN json_extract(j.value, '$.value') END, ' ') FROM json_each(CASE WHEN json_valid(c.phones) AND json_type(c.phones) = 'array' THEN c.phones ELSE '[]' END) AS j) AS phones,
    COALESCE(c.middle_name, '') || ' ' ||
        COALESCE(c.organization, '') || ' ' ||
        COALESCE(c.department, '') || ' ' ||
        COALESCE(c.job_title, '') || ' ' ||
        COALESCE(c.role, '') || ' ' ||
        COALESCE(c.address, '') || ' ' ||
        COALESCE(c.how_we_met, '') || ' ' ||
        COALESCE(c.food_preference, '') || ' ' ||
        COALESCE(c.work_information, '') || ' ' ||
        COALESCE(c.contact_information, '') || ' ' ||
        COALESCE(c.note, '') || ' ' ||
        COALESCE((SELECT group_concat(CASE WHEN j.type = 'object' THEN COALESCE(json_extract(j.value, '$.street'), '') || ' ' || COALESCE(json_extract(j.value, '$.city'), '') || ' ' || COALESCE(json_extract(j.value, '$.region'), '') || ' ' || COALESCE(json_extract(j.value, '$.postal'), '') || ' ' || COALESCE(json_extract(j.value, '$.country'), '') END, ' ') FROM json_each(CASE WHEN json_valid(c.addresses) AND json_type(c.addresses) = 'array' THEN c.addresses ELSE '[]' END) AS j), '') || ' ' ||
        COALESCE((SELECT group_concat(CASE WHEN j.type = 'object' THEN json_extract(j.value, '$.value') END, ' ') FROM json_each(CASE WHEN json_valid(c.urls) AND json_type(c.urls) = 'array' THEN c.urls ELSE '[]' END) AS j), '') || ' ' ||
        COALESCE((SELECT group_concat(CASE WHEN j.type = 'object' THEN json_extract(j.value, '$.value') END, ' ') FROM json_each(CASE WHEN json_valid(c.impps) AND json_type(c.impps) = 'array' THEN c.impps ELSE '[]' END) AS j), '') || ' ' ||
        COALESCE((SELECT group_concat(j.atom, ' ') FROM json_each(CASE WHEN json_valid(c.circles) AND json_type(c.circles) = 'array' THEN c.circles ELSE '[]' END) AS j), '') || ' ' ||
        COALESCE((SELECT group_concat(j.atom, ' ') FROM json_each(CASE WHEN json_valid(c.custom_fields) AND json_type(c.custom_fields) = 'object' THEN c.custom_fields ELSE '{}' END) AS j), '') AS details
FROM contacts c;

CREATE TRIGGER contacts_fts_ai AFTER INSERT ON contacts BEGIN
    INSERT INTO contacts_fts(rowid, firstname, lastname, nickname, email, phone, emails, phones, details) SELECT id, firstname, lastname, nickname, email, phone, emails, phones, details FROM contacts_search WHERE id = new.id;
END;

CREATE TRIGGER contacts_fts_au AFTER UPDATE OF firstname, lastname, nickname, email, phone, emails, phones, middle_name, organization, department, job_title, role, address, how_we_met, food_preference, work_information, contact_information, note, addresses, urls, impps, circles, custom_fields ON contacts BEGIN
    DELETE FROM contacts_fts WHERE rowid = old.id;
    INSERT INTO contacts_fts(rowid, firstname, lastname, nickname, email, phone, emails, phones, details) SELECT id, firstname, lastname, nickname, email, phone, emails, phones, details FROM contacts_search WHERE id = new.id;
END;

DELETE FROM contacts_fts;
INSERT INTO contacts_fts(rowid, firstname, lastname, nickname, email, phone, emails, phones, details) SELECT id, firstname, lastname, nickname, email, phone, emails, phones, details FROM contacts_search;
