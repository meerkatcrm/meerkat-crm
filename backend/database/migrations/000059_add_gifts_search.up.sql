-- Full-text search for gifts, built like the indexes of migration 41: the rowid is the
-- gift's id, triggers keep it in sync, and every query joins back to gifts, which filters
-- by user.
--
-- A later migration that recreates gifts drops these triggers with the table, and must
-- recreate them and rebuild the index (DELETE FROM gifts_fts; INSERT ... SELECT).

CREATE VIRTUAL TABLE gifts_fts USING fts5(
    title, description,
    tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TRIGGER gifts_fts_ai AFTER INSERT ON gifts BEGIN
    INSERT INTO gifts_fts(rowid, title, description) VALUES (new.id, new.title, new.description);
END;
CREATE TRIGGER gifts_fts_au AFTER UPDATE OF title, description ON gifts BEGIN
    DELETE FROM gifts_fts WHERE rowid = old.id;
    INSERT INTO gifts_fts(rowid, title, description) VALUES (new.id, new.title, new.description);
END;
CREATE TRIGGER gifts_fts_ad AFTER DELETE ON gifts BEGIN
    DELETE FROM gifts_fts WHERE rowid = old.id;
END;
INSERT INTO gifts_fts(rowid, title, description) SELECT id, title, description FROM gifts;
