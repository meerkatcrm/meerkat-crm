-- The day of the month a recurring reminder aims for. A reminder set for the 31st
-- falls on the 28th in February; without this it stayed on the 28th from then on.
-- Existing reminders aim for the day they are on now.
ALTER TABLE reminders ADD COLUMN anchor_day INTEGER NOT NULL DEFAULT 0;
UPDATE reminders SET anchor_day = COALESCE(CAST(strftime('%d', remind_at) AS INTEGER), 0);
