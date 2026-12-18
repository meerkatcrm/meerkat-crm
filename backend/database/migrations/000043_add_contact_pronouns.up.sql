-- Free-text pronouns ("she/her"), shown next to gender.
ALTER TABLE contacts ADD COLUMN pronouns TEXT NOT NULL DEFAULT '';
