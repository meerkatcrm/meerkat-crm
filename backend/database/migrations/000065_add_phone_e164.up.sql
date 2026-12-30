-- NULL: never chosen (the web app asks). '': chosen to be none.
ALTER TABLE users ADD COLUMN default_country TEXT;
-- The parser version the derived fields of contacts.phones were last computed with.
CREATE TABLE phone_parser_state (id INTEGER PRIMARY KEY CHECK (id = 1), version TEXT NOT NULL);
