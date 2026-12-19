-- Deleted contacts now stay in the trash with their photo and their notes' images, which are
-- removed when the contact is purged. Before this, deleting a contact or a note removed the files
-- at once, and merging two contacts could leave the deleted one naming the photo the kept one
-- uses. So rows deleted until now must not name files: restoring one would show a broken picture,
-- and purging one could remove a file that is in use.
UPDATE contacts SET photo = '', photo_thumbnail_file = '', photo_thumbnail = '' WHERE deleted_at IS NOT NULL;
UPDATE notes SET image = '' WHERE deleted_at IS NOT NULL;
