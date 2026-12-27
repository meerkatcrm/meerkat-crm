-- When this database got the trash. Contacts deleted before then had no trash to be
-- restored from, and many are older than the retention: without this the first purge
-- after the upgrade would delete them for good before anyone saw them in the trash.
-- The purge counts their retention from this time instead of from their deletion.
CREATE TABLE trash_epoch (
    id         INTEGER  PRIMARY KEY CHECK (id = 1),
    started_at DATETIME NOT NULL
);
INSERT INTO trash_epoch (id, started_at) VALUES (1, CURRENT_TIMESTAMP);
