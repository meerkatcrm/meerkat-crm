-- Set when the user removes a contact's Immich link by hand: a sync then does not
-- link the contact by name again.
ALTER TABLE contacts ADD COLUMN immich_unlinked BOOLEAN NOT NULL DEFAULT 0;
