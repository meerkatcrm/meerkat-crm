import { useState, useCallback } from 'react';
import { getContactGifts, createGift, updateGift, deleteGift, giftBody, Gift, GiftBody } from '../api/gifts';
import { handleFetchError, handleError, ErrorNotifier } from '../utils/errorHandler';
import { todayISO } from '../utils/today';

/** The gifts of a contact, and the dialog that adds and edits them. */
export function useGifts(contactId: string | undefined, notifier?: ErrorNotifier) {
  const [gifts, setGifts] = useState<Gift[]>([]);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editingGift, setEditingGift] = useState<Gift | null>(null);

  const refreshGifts = useCallback(async () => {
    if (!contactId) return;
    try {
      setGifts(await getContactGifts(contactId));
    } catch (err) {
      handleFetchError(err, 'fetching gifts');
    }
  }, [contactId]);

  const closeDialog = () => {
    setDialogOpen(false);
    setEditingGift(null);
  };

  // Throws, so the dialog stays open and shows what went wrong.
  const handleSaveGift = async (data: GiftBody) => {
    if (editingGift) {
      await updateGift(editingGift.ID, data);
    } else {
      await createGift(data);
    }
    await refreshGifts();
    closeDialog();
  };

  const handleAddGift = () => {
    setEditingGift(null);
    setDialogOpen(true);
  };

  const handleEditGift = (gift: Gift) => {
    setEditingGift(gift);
    setDialogOpen(true);
  };

  const handleDeleteGift = async (giftId: number) => {
    try {
      await deleteGift(giftId);
      await refreshGifts();
    } catch (err) {
      handleError(err, { operation: 'deleting gift' }, notifier);
    }
  };

  /** An idea that was given: today, unless the idea already names its day. */
  const handleMarkGiftGiven = async (gift: Gift) => {
    try {
      await updateGift(gift.ID, { ...giftBody(gift), status: 'given', date: gift.date || todayISO() });
      await refreshGifts();
    } catch (err) {
      handleError(err, { operation: 'updating gift' }, notifier);
    }
  };

  return {
    gifts,
    dialogOpen,
    editingGift,
    refreshGifts,
    closeDialog,
    handleSaveGift,
    handleAddGift,
    handleEditGift,
    handleDeleteGift,
    handleMarkGiftGiven,
  };
}
