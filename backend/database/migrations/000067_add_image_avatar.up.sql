-- The file the profile picture was cut to from this image. The image is the contact's
-- profile picture as long as contacts.photo names that file: a sync or an import that
-- replaces the photo needs to know nothing about images.
ALTER TABLE images ADD COLUMN avatar TEXT NOT NULL DEFAULT '';
