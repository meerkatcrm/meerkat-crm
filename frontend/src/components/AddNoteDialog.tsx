import { useState } from 'react';
import {
  DialogTitle,
  DialogContent,
  DialogActions,
  TextField,
  Button,
  Box,
} from '@mui/material';
import AppDialog from './AppDialog';
import { ApiError } from '../api/client';
import { useTranslation } from 'react-i18next';
import { useDateFormat } from '../DateFormatProvider';
import DateField from './DateField';
import { todayISO } from '../utils/today';
import ImageAttachmentField from './ImageAttachmentField';

interface AddNoteDialogProps {
  open: boolean;
  onClose: () => void;
  onSave: (content: string, date: string, images: File[]) => Promise<void>;
  /** The contact the note is about, when it is about one. */
  contactId?: number;
}

export default function AddNoteDialog({ open, onClose, onSave, contactId }: AddNoteDialogProps) {
  const { t } = useTranslation();
  const { formatDate, parseDateInput } = useDateFormat();
  const [content, setContent] = useState('');
  const [date, setDate] = useState(formatDate(todayISO()));
  const [images, setImages] = useState<File[]>([]);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  const handleSave = async () => {
    if (!content.trim()) {
      setError(t('noteDialog.required'));
      return;
    }

    const parsedDate = parseDateInput(date);
    if (date && !parsedDate) {
      setError(t('noteDialog.dateError'));
      return;
    }

    setSaving(true);
    try {
      await onSave(content, parsedDate || todayISO(), images);
      handleClose();
    } catch (err) {
      // What the server refused, such as a text that is too long, when it said so.
      setError(err instanceof ApiError && err.details ? err.getDisplayMessage() : t('noteDialog.saveError'));
    } finally {
      setSaving(false);
    }
  };

  const handleClose = () => {
    setContent('');
    setDate(formatDate(todayISO()));
    setImages([]);
    setError('');
    onClose();
  };

  return (
    <AppDialog open={open} onClose={handleClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t('noteDialog.title')}</DialogTitle>
      <DialogContent>
        <Box sx={{ pt: 1, display: 'flex', flexDirection: 'column', gap: 2 }}>
          <TextField
            label={t('noteDialog.content')}
            placeholder={t('noteDialog.contentPlaceholder')}
            multiline
            rows={4}
            value={content}
            onChange={(e) => {
              setContent(e.target.value);
              setError('');
            }}
            error={!!error}
            helperText={error}
            fullWidth
            required
            autoFocus
          />
          <DateField label={t('noteDialog.date')} value={date} onChange={setDate} fullWidth />
          <ImageAttachmentField value={images} onChange={(next) => setImages(next as File[])} date={date} contactId={contactId} />
        </Box>
      </DialogContent>
      <DialogActions>
        <Button onClick={handleClose} disabled={saving}>
          {t('noteDialog.cancel')}
        </Button>
        <Button onClick={handleSave} variant="contained" disabled={saving}>
          {saving ? t('common.saving') : t('noteDialog.save')}
        </Button>
      </DialogActions>
    </AppDialog>
  );
}
