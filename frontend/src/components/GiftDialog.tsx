import { useState, useEffect } from 'react';
import {
  DialogTitle,
  DialogContent,
  DialogActions,
  TextField,
  Button,
  Box,
  Autocomplete,
  Chip,
  CircularProgress,
  ToggleButton,
  ToggleButtonGroup,
} from '@mui/material';
import AppDialog from './AppDialog';
import DateField from './DateField';
import { useTranslation } from 'react-i18next';
import { Gift, GiftBody, GiftStatus, GIFT_STATUSES } from '../api/gifts';
import { useContactSearch } from '../hooks/useContactSearch';
import { useDateFormat } from '../DateFormatProvider';
import { contactDisplayName } from '../utils/contactName';
import { getErrorMessage } from '../utils/errorHandler';

/** What the contact picker needs of a contact. */
export interface GiftContactOption {
  ID: number;
  firstname?: string;
  lastname?: string;
  nickname?: string;
}

interface GiftDialogProps {
  open: boolean;
  onClose: () => void;
  onSave: (data: GiftBody) => Promise<void>;
  /** The gift to edit; without one the dialog adds a gift. */
  gift?: Gift | null;
  /** The contact whose page this is: a new gift starts out as theirs. */
  contact: GiftContactOption;
}

const contactLabel = (contact: GiftContactOption) => contactDisplayName(contact, { nickname: true });

export default function GiftDialog({ open, onClose, onSave, gift, contact }: GiftDialogProps) {
  const { t } = useTranslation();
  const { dateFormat, formatDate, parsePartialDateInput } = useDateFormat();
  const dateFormats = t(`employmentHistory.dateFormats.${dateFormat}`);
  const [status, setStatus] = useState<GiftStatus>('idea');
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [url, setUrl] = useState('');
  const [date, setDate] = useState('');
  const [contacts, setContacts] = useState<GiftContactOption[]>([]);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const { options, loading, search, setSearch } = useContactSearch(open);

  // Filled when the dialog opens, and left alone while it is open: a refresh of the
  // page behind it must not replace what is being typed.
  useEffect(() => {
    if (!open) return;
    setStatus(gift?.status ?? 'idea');
    setTitle(gift?.title ?? '');
    setDescription(gift?.description ?? '');
    setUrl(gift?.url ?? '');
    setDate(formatDate(gift?.date ?? ''));
    setContacts(gift ? gift.contacts : [contact]);
    setError('');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, gift?.ID]);

  const handleSave = async () => {
    if (!title.trim()) {
      setError(t('gifts.titleRequired'));
      return;
    }
    if (contacts.length === 0) {
      setError(t('gifts.contactRequired'));
      return;
    }
    const parsedDate = parsePartialDateInput(date);
    if (parsedDate === null) {
      setError(t('employmentHistory.dateFormatError', { formats: dateFormats }));
      return;
    }

    setSaving(true);
    try {
      await onSave({
        title: title.trim(),
        description: description.trim(),
        url: url.trim(),
        status,
        date: parsedDate,
        contact_ids: contacts.map((c) => c.ID),
      });
    } catch (err) {
      setError(getErrorMessage(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <AppDialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{gift ? t('gifts.editGift') : t('gifts.addGift')}</DialogTitle>
      <DialogContent>
        <Box sx={{ pt: 1, display: 'flex', flexDirection: 'column', gap: 2 }}>
          <ToggleButtonGroup
            value={status}
            exclusive
            fullWidth
            size="small"
            color="primary"
            aria-label={t('gifts.status')}
            onChange={(_, next: GiftStatus | null) => next && setStatus(next)}
          >
            {GIFT_STATUSES.map((s) => (
              <ToggleButton key={s} value={s}>
                {t(`gifts.statuses.${s}`)}
              </ToggleButton>
            ))}
          </ToggleButtonGroup>
          <TextField
            label={t('gifts.giftTitle')}
            value={title}
            onChange={(e) => { setTitle(e.target.value); setError(''); }}
            fullWidth
            required
            autoFocus
            slotProps={{ htmlInput: { maxLength: 200 } }}
          />
          <TextField
            label={t('gifts.description')}
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            multiline
            rows={3}
            fullWidth
            slotProps={{ htmlInput: { maxLength: 2000 } }}
          />
          <TextField
            label={t('gifts.link')}
            placeholder="https://"
            value={url}
            onChange={(e) => { setUrl(e.target.value); setError(''); }}
            type="url"
            fullWidth
            slotProps={{ htmlInput: { maxLength: 2000 } }}
          />
          <DateField
            partial
            label={t(status === 'idea' ? 'gifts.dateIdea' : 'gifts.date')}
            helperText={dateFormats}
            value={date}
            onChange={(v) => { setDate(v); setError(''); }}
            fullWidth
          />
          <Autocomplete
            multiple
            options={options as GiftContactOption[]}
            getOptionLabel={contactLabel}
            value={contacts}
            onChange={(_, next) => { setContacts(next); setError(''); }}
            onInputChange={(_, value) => setSearch(value)}
            inputValue={search}
            loading={loading}
            filterOptions={(x) => x}
            isOptionEqualToValue={(option, value) => option.ID === value.ID}
            renderInput={(params) => (
              <TextField
                {...params}
                label={t(status === 'received' ? 'gifts.contactsFrom' : 'gifts.contactsFor')}
                slotProps={{
                  ...params.slotProps,
                  input: {
                    ...params.slotProps.input,
                    endAdornment: (
                      <>
                        {loading ? <CircularProgress color="inherit" size={20} /> : null}
                        {params.slotProps.input.endAdornment}
                      </>
                    ),
                  },
                }}
              />
            )}
            renderValue={(value, getItemProps) =>
              value.map((c, index) => <Chip label={contactLabel(c)} {...getItemProps({ index })} key={c.ID} />)
            }
          />
          {error && (
            <Box role="alert" sx={{ color: 'error.main', fontSize: '0.875rem' }}>{error}</Box>
          )}
        </Box>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={saving}>{t('common.cancel')}</Button>
        <Button onClick={handleSave} variant="contained" disabled={saving}>
          {saving ? t('common.saving') : t('common.save')}
        </Button>
      </DialogActions>
    </AppDialog>
  );
}
