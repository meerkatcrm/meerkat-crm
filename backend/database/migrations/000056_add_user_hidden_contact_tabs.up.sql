-- Per-user setting: the optional tabs of a contact's page that the user switched off,
-- as a JSON array of tab keys. The hidden tabs are stored, not the shown ones, so a tab
-- added later shows for everyone without another migration. NULL means none are hidden.
ALTER TABLE users ADD COLUMN hidden_contact_tabs TEXT DEFAULT NULL;
