-- The images of notes, activities and contacts, in the order the user sets. Each file is
-- a JPEG in the profile photo directory. notes.image and activities.image stay and always
-- name the first image, for apps that know one image only.
-- AUTOINCREMENT: browsers cache an image by its id for good, so an id is never used again.
CREATE TABLE IF NOT EXISTS images (
    id          INTEGER  PRIMARY KEY AUTOINCREMENT,
    user_id     INTEGER  NOT NULL,
    note_id     INTEGER,
    activity_id INTEGER,
    contact_id  INTEGER,
    position    INTEGER  NOT NULL DEFAULT 0,
    file        TEXT     NOT NULL,
    created_at  DATETIME NOT NULL,
    CHECK ((note_id IS NOT NULL) + (activity_id IS NOT NULL) + (contact_id IS NOT NULL) = 1),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (note_id) REFERENCES notes(id) ON DELETE CASCADE,
    FOREIGN KEY (activity_id) REFERENCES activities(id) ON DELETE CASCADE,
    FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_images_user ON images(user_id);
CREATE INDEX IF NOT EXISTS idx_images_note ON images(note_id, position);
CREATE INDEX IF NOT EXISTS idx_images_activity ON images(activity_id, position);
CREATE INDEX IF NOT EXISTS idx_images_contact ON images(contact_id, position);

-- A deleted note may be in the trash with its contact, and comes back with its image. The
-- file of a deleted activity is gone.
INSERT INTO images (user_id, note_id, file, created_at)
SELECT user_id, id, image, COALESCE(updated_at, CURRENT_TIMESTAMP) FROM notes
WHERE image <> '' AND user_id IN (SELECT id FROM users);
INSERT INTO images (user_id, activity_id, file, created_at)
SELECT user_id, id, image, COALESCE(updated_at, CURRENT_TIMESTAMP) FROM activities
WHERE image <> '' AND deleted_at IS NULL AND user_id IN (SELECT id FROM users);
