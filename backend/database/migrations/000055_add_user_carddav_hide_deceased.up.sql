-- Per-user setting: whether the built-in CardDAV server leaves deceased contacts out of
-- the address book it shows the user's devices. Off unless the user turns it on.
ALTER TABLE users ADD COLUMN carddav_hide_deceased BOOLEAN NOT NULL DEFAULT 0;
