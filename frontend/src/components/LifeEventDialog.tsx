import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  DialogTitle,
  DialogContent,
  DialogActions,
  TextField,
  Button,
  Box,
  FormControl,
  FormHelperText,
  InputLabel,
  Select,
  MenuItem,
  IconButton,
} from '@mui/material';
import DeleteIcon from '@mui/icons-material/Delete';
import AppDialog from './AppDialog';
import { useConfirm } from './ConfirmDialog';
import { ApiError } from '../api/client';
import { useDateFormat } from '../DateFormatProvider';
import {
  LIFE_EVENT_TYPES, LifeEvent, lifeEventTypeKey,
  createLifeEvent, updateLifeEvent, deleteLifeEvent,
} from '../api/lifeEvents';

interface LifeEventDialogProps {
  contactId: number;
  /** The event to edit; without one the dialog adds an event. */
  event?: LifeEvent;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

const CUSTOM = 'custom';

/** Adds or edits a life event. Mount it only while it is open: it starts from `event`. */
export default function LifeEventDialog({ contactId, event, onClose, onSaved }: LifeEventDialogProps) {
  const { t } = useTranslation();
  const { confirm, confirmDialog } = useConfirm();
  const { formatBirthdayForInput, parseBirthdayInput, autoFormatBirthdayInput, getBirthdayPlaceholder } = useDateFormat();
  const preset = !event || (LIFE_EVENT_TYPES as readonly string[]).includes(event.type);
  const [type, setType] = useState(event ? (preset ? event.type : CUSTOM) : '');
  const [customType, setCustomType] = useState(event && !preset ? event.type : '');
  const [date, setDate] = useState(event ? formatBirthdayForInput(event.date) : '');
  const [note, setNote] = useState(event?.note ?? '');
  const [typeError, setTypeError] = useState('');
  const [dateError, setDateError] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  const run = async (action: () => Promise<void>) => {
    setSaving(true);
    try {
      await action();
      await onSaved();
      onClose();
    } catch (err) {
      // What the server refused, when it said so.
      setError(err instanceof ApiError && err.details ? err.getDisplayMessage() : t('lifeEvents.saveError'));
      setSaving(false);
    }
  };

  const handleSave = () => {
    const effectiveType = type === CUSTOM ? customType.trim() : type;
    const parsed = parseBirthdayInput(date);
    setTypeError(effectiveType ? '' : t('lifeEvents.typeRequired'));
    setDateError(parsed ? '' : t('contactDetail.birthdayError'));
    if (!effectiveType || !parsed) return;

    const data = { type: effectiveType, date: parsed, note: note.trim() };
    void run(() => (event ? updateLifeEvent(contactId, event.ID, data) : createLifeEvent(contactId, data)));
  };

  const handleDelete = async () => {
    if (!event) return;
    if (await confirm({ message: t('lifeEvents.deleteConfirm'), confirmLabel: t('common.delete'), destructive: true })) {
      void run(() => deleteLifeEvent(contactId, event.ID));
    }
  };

  return (
    <AppDialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{event ? t('lifeEvents.edit') : t('lifeEvents.add')}</DialogTitle>
      <DialogContent>
        <Box sx={{ pt: 1, display: 'flex', flexDirection: 'column', gap: 2 }}>
          <FormControl fullWidth required error={!!typeError && type !== CUSTOM}>
            <InputLabel id="life-event-type-label">{t('lifeEvents.type')}</InputLabel>
            <Select
              labelId="life-event-type-label"
              value={type}
              label={t('lifeEvents.type')}
              onChange={(e) => {
                setType(e.target.value);
                setTypeError('');
              }}
            >
              <MenuItem value={CUSTOM}>{t('lifeEvents.customType')}</MenuItem>
              {LIFE_EVENT_TYPES.map((name) => (
                <MenuItem key={name} value={name}>{t(lifeEventTypeKey(name), name)}</MenuItem>
              ))}
            </Select>
            {type !== CUSTOM && typeError && <FormHelperText>{typeError}</FormHelperText>}
          </FormControl>
          {type === CUSTOM && (
            <TextField
              label={t('lifeEvents.customTypeLabel')}
              value={customType}
              onChange={(e) => {
                setCustomType(e.target.value);
                setTypeError('');
              }}
              error={!!typeError}
              helperText={typeError}
              slotProps={{ htmlInput: { maxLength: 50 } }}
              fullWidth
              required
              autoFocus
            />
          )}
          <TextField
            label={t('lifeEvents.date')}
            value={date}
            onChange={(e) => {
              setDate(autoFormatBirthdayInput(e.target.value, date));
              setDateError('');
            }}
            placeholder={getBirthdayPlaceholder()}
            error={!!dateError}
            helperText={dateError || t('contacts.birthdayFormat')}
            fullWidth
            required
          />
          <TextField
            label={t('lifeEvents.note')}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            slotProps={{ htmlInput: { maxLength: 1000 } }}
            multiline
            minRows={2}
            fullWidth
          />
          {error && <Alert severity="error">{error}</Alert>}
        </Box>
      </DialogContent>
      <DialogActions sx={{ justifyContent: 'space-between', px: 3, pb: 2 }}>
        {event ? (
          <IconButton color="error" onClick={handleDelete} disabled={saving} aria-label={t('common.delete')}>
            <DeleteIcon />
          </IconButton>
        ) : <span />}
        <Box>
          <Button onClick={onClose} disabled={saving} sx={{ mr: 1 }}>{t('common.cancel')}</Button>
          <Button onClick={handleSave} variant="contained" disabled={saving}>{t('common.save')}</Button>
        </Box>
      </DialogActions>
      {confirmDialog}
    </AppDialog>
  );
}
