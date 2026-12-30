-- What a circle is beyond its name: a colour and a description. Which contacts are
-- in a circle stays in contacts.circles, a list of names, so a circle needs no row
-- here to exist. A row is written when a circle gets a colour or a description, or
-- is created before any contact is in it. A row matches the name in contacts.circles
-- without regard to case.
CREATE TABLE IF NOT EXISTS circles (
    id          INTEGER  PRIMARY KEY AUTOINCREMENT,
    created_at  DATETIME,
    updated_at  DATETIME,
    user_id     INTEGER  NOT NULL,
    name        TEXT     NOT NULL,
    color       TEXT     NOT NULL DEFAULT '',
    description TEXT     NOT NULL DEFAULT '',
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_circles_user_name ON circles(user_id, name);
