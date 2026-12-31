import { useState } from 'react';
import { createNote } from '../api/notes';
import { createActivity, addContactToActivities } from '../api/activities';
import { saveImages } from '../api/images';
import { handleError, ErrorNotifier } from '../utils/errorHandler';

export function useContactDialogs(
  contactId: string | undefined,
  onRefresh: () => Promise<void>,
  notifier?: ErrorNotifier
) {
  const [noteDialogOpen, setNoteDialogOpen] = useState(false);
  const [activityDialogOpen, setActivityDialogOpen] = useState(false);

  const handleSaveNote = async (content: string, date: string, images: File[] = []) => {
    if (!contactId) return;

    try {
      // The note exists once created: a failed image upload is reported, not thrown,
      // so the dialog closes instead of offering a retry that would duplicate it.
      const note = await createNote(contactId, {
        content,
        date: new Date(date).toISOString(),
        contact_id: parseInt(contactId)
      });
      if (images.length > 0) await saveImages('notes', note.ID, images).catch((err) => handleError(err, { operation: 'uploading image' }, notifier));
      await onRefresh();
    } catch (err) {
      // The dialog shows why, next to what was typed; it needs the error itself for that.
      handleError(err, { operation: 'saving note' });
      throw err;
    }
  };

  const handleSaveActivity = async (activity: {
    title: string;
    description: string;
    location: string;
    date: string;
    end_date: string | null;
    contact_ids: number[];
  }, images: File[] = []) => {
    try {
      const created = await createActivity({
        title: activity.title,
        description: activity.description,
        location: activity.location,
        date: new Date(activity.date).toISOString(),
        end_date: activity.end_date,
        contact_ids: activity.contact_ids
      });
      if (images.length > 0) await saveImages('activities', created.ID, images).catch((err) => handleError(err, { operation: 'uploading image' }, notifier));
      await onRefresh();
    } catch (err) {
      // The dialog shows why, next to what was typed; it needs the error itself for that.
      handleError(err, { operation: 'saving activity' });
      throw err;
    }
  };

  const handleAddToActivities = async (activityIds: number[]) => {
    if (!contactId) return;

    try {
      await addContactToActivities(contactId, activityIds);
      await onRefresh();
    } catch (err) {
      // The dialog shows why, next to what was chosen; it needs the error itself for that.
      handleError(err, { operation: 'adding contact to activities' });
      throw err;
    }
  };

  return {
    noteDialogOpen,
    activityDialogOpen,
    setNoteDialogOpen,
    setActivityDialogOpen,
    handleSaveNote,
    handleSaveActivity,
    handleAddToActivities
  };
}
