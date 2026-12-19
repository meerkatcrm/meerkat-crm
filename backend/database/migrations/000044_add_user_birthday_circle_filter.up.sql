-- Which circles' contacts appear in upcoming birthdays (dashboard, reminder email, webhook).
-- Same shape as the CardDAV circle filter: mode is all, include or exclude.
ALTER TABLE users ADD COLUMN birthday_circle_mode TEXT DEFAULT 'all' NOT NULL;
ALTER TABLE users ADD COLUMN birthday_circles TEXT;
