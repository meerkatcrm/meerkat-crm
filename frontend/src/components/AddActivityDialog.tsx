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
import { ApiError } from '../api/client';
import { useTranslation } from 'react-i18next';
import { Contact, getContact } from '../api/contacts';
import { Activity } from '../api/activities';
import ExistingActivitiesPicker from './ExistingActivitiesPicker';
import { useContactSearch } from '../hooks/useContactSearch';
import { useDateFormat } from '../DateFormatProvider';
import ActivityDateFields from './ActivityDateFields';
import { endDateToSend } from '../utils/activityDates';
import { todayISO } from '../utils/today';
import { contactDisplayName } from '../utils/contactName';
import ImageAttachmentField from './ImageAttachmentField';
import AddCircleButton, { addContacts } from './AddCircleButton';

interface AddActivityDialogProps {
  open: boolean;
  onClose: () => void;
  onSave: (activity: {
    title: string;
    description: string;
    location: string;
    date: string;
    end_date: string | null;
    contact_ids: number[];
  }, images: File[]) => Promise<void>;
  preselectedContactId?: number;
  /** Offers existing activities too: adds the preselected contact to the chosen ones. */
  onAddToExisting?: (activityIds: number[]) => Promise<void>;
}

export default function AddActivityDialog({
  open,
  onClose,
  onSave,
  preselectedContactId,
  onAddToExisting,
}: AddActivityDialogProps) {
  const { t } = useTranslation();
  const { formatDate, parseDateInput } = useDateFormat();
  const [mode, setMode] = useState<'new' | 'existing'>('new');
  const [existing, setExisting] = useState<Activity[]>([]);
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [location, setLocation] = useState('');
  const [date, setDate] = useState(formatDate(todayISO()));
  const [endDate, setEndDate] = useState('');
  const [selectedContacts, setSelectedContacts] = useState<Contact[]>([]);
  const [images, setImages] = useState<File[]>([]);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  // Saving before the preselected contact arrives would store the activity without it.
  const [loadingPreselected, setLoadingPreselected] = useState(false);
  const [loadingCircle, setLoadingCircle] = useState(false);
  const {
    options: contacts,
    loading,
    search: searchInput,
    setSearch: setSearchInput,
  } = useContactSearch(open);

  // Load preselected contact on open
  useEffect(() => {
    // The picker's options come from useContactSearch either way.
    if (!open || !preselectedContactId) return;

    // Fetched by id: looking for it in a page of the contact list misses
    // everyone beyond that page.
    let cancelled = false;
    const loadPreselected = async () => {
      setLoadingPreselected(true);
      try {
        const preselected = await getContact(preselectedContactId, ['ID', 'firstname', 'lastname', 'nickname']);
        if (!cancelled) {
          // Merged, not replaced: a circle may have been added while this was loading.
          setSelectedContacts((prev) => addContacts([preselected], prev));
        }
      } catch (err) {
        console.error('Failed to load preselected contact:', err);
      } finally {
        if (!cancelled) {
          setLoadingPreselected(false);
        }
      }
    };
    loadPreselected();
    return () => {
      cancelled = true;
      setLoadingPreselected(false);
    };
  }, [open, preselectedContactId]);

  const handleAddToExisting = async () => {
    if (!onAddToExisting || existing.length === 0) return;
    setSaving(true);
    try {
      await onAddToExisting(existing.map((a) => a.ID));
      handleClose();
    } catch (err) {
      setError(err instanceof ApiError && err.details ? err.getDisplayMessage() : t('activityDialog.addToExistingError'));
    } finally {
      setSaving(false);
    }
  };

  const handleSave = async () => {
    if (!title.trim() || !date) {
      setError(t('activityDialog.required'));
      return;
    }

    const parsedDate = parseDateInput(date);
    if (!parsedDate) {
      setError(t('activityDialog.dateError'));
      return;
    }
    const parsedEndDate = endDateToSend(parsedDate, parseDateInput(endDate));
    if (parsedEndDate === undefined) {
      setError(t('activityDialog.endDateError'));
      return;
    }

    setSaving(true);
    try {
      await onSave({
        title,
        description,
        location,
        date: parsedDate,
        end_date: parsedEndDate,
        contact_ids: selectedContacts.map((c) => c.ID),
      }, images);
      handleClose();
    } catch (err) {
      // What the server refused, such as a text that is too long, when it said so.
      setError(err instanceof ApiError && err.details ? err.getDisplayMessage() : t('activityDialog.saveError'));
    } finally {
      setSaving(false);
    }
  };

  const handleClose = () => {
    setMode('new');
    setExisting([]);
    setTitle('');
    setDescription('');
    setLocation('');
    setDate(formatDate(todayISO()));
    setEndDate('');
    setSelectedContacts([]);
    setSearchInput('');
    setImages([]);
    setError('');
    onClose();
  };

  const canAddToExisting = !!preselectedContactId && !!onAddToExisting;
  const showExisting = canAddToExisting && mode === 'existing';

  const getContactLabel = (contact: Contact) => contactDisplayName(contact, { nickname: true });

  return (
    <AppDialog open={open} onClose={handleClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t('activityDialog.title')}</DialogTitle>
      <DialogContent>
        <Box sx={{ pt: 1, display: 'flex', flexDirection: 'column', gap: 2 }}>
          {canAddToExisting && (
            <ToggleButtonGroup
              value={mode}
              exclusive
              fullWidth
              size="small"
              color="primary"
              disabled={saving}
              aria-label={t('activityDialog.newOrExisting')}
              onChange={(_, next: 'new' | 'existing' | null) => {
                if (!next) return;
                setMode(next);
                setError('');
              }}
            >
              <ToggleButton value="new">{t('activityDialog.newActivity')}</ToggleButton>
              <ToggleButton value="existing">{t('activityDialog.existingActivities')}</ToggleButton>
            </ToggleButtonGroup>
          )}

          {showExisting ? (
            <ExistingActivitiesPicker
              contactId={preselectedContactId}
              value={existing}
              onChange={(next) => {
                setExisting(next);
                setError('');
              }}
              // Whoever typed a title before noticing that the activity exists finds it at once.
              initialSearch={title}
              error={error}
            />
          ) : (
            <>
              <TextField
                label={t('activityDialog.activityTitle')}
                placeholder={t('activityDialog.titlePlaceholder')}
                value={title}
                onChange={(e) => {
                  setTitle(e.target.value);
                  setError('');
                }}
                error={!!error}
                helperText={error}
                fullWidth
                required
                autoFocus
              />

              <TextField
                label={t('activityDialog.description')}
                placeholder={t('activityDialog.descriptionPlaceholder')}
                multiline
                rows={3}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                fullWidth
              />

              <TextField
                label={t('activityDialog.location')}
                placeholder={t('activityDialog.locationPlaceholder')}
                value={location}
                onChange={(e) => setLocation(e.target.value)}
                fullWidth
              />

              <ActivityDateFields
                date={date}
                endDate={endDate}
                onChange={(next) => {
                  setDate(next.date);
                  setEndDate(next.endDate);
                }}
                required
              />

              <Autocomplete
                multiple
                options={contacts}
                getOptionLabel={getContactLabel}
                value={selectedContacts}
                onChange={(_, newValue) => setSelectedContacts(newValue)}
                onInputChange={(_, value) => setSearchInput(value)}
                inputValue={searchInput}
                loading={loading}
                filterOptions={(x) => x}
                isOptionEqualToValue={(option, value) => option.ID === value.ID}
                renderInput={(params) => (
                  <TextField
                    {...params}
                    label={t('activityDialog.contacts')}
                    placeholder={t('activityDialog.selectContacts')}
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
                      }
                    }}
                  />
                )}
                renderValue={(value, getItemProps) =>
                  value.map((contact, index) => (
                    <Chip
                      label={getContactLabel(contact)}
                      {...getItemProps({ index })}
                      key={contact.ID}
                    />
                  ))
                }
              />
              <AddCircleButton
                onAdd={(added) => setSelectedContacts((prev) => addContacts(prev, added))}
                onLoadingChange={setLoadingCircle}
              />

              <ImageAttachmentField value={images} onChange={(next) => setImages(next as File[])} date={date} endDate={endDate} />
            </>
          )}
        </Box>
      </DialogContent>
      <DialogActions>
        <Button onClick={handleClose} disabled={saving}>
          {t('activityDialog.cancel')}
        </Button>
        {showExisting ? (
          <Button onClick={handleAddToExisting} variant="contained" disabled={saving || existing.length === 0}>
            {t('activityDialog.addToExisting')}
          </Button>
        ) : (
          <Button onClick={handleSave} variant="contained" disabled={saving || loadingPreselected || loadingCircle}>
            {saving ? t('common.saving') : t('activityDialog.save')}
          </Button>
        )}
      </DialogActions>
    </AppDialog>
  );
}
