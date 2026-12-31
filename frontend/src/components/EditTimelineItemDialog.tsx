import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  DialogTitle,
  DialogContent,
  DialogActions,
  TextField,
  Button,
  Box,
  Autocomplete,
  Chip,
  IconButton
} from '@mui/material';
import AppDialog from './AppDialog';
import { useConfirm } from './ConfirmDialog';
import { useContactSearch } from '../hooks/useContactSearch';
import DeleteIcon from '@mui/icons-material/Delete';
import ActivityDateFields from './ActivityDateFields';
import DateField from './DateField';
import { contactDisplayName } from '../utils/contactName';
import { StagedImage } from '../api/images';
import ImageAttachmentField from './ImageAttachmentField';
import AddCircleButton, { addContacts } from './AddCircleButton';

type TimelineContact = { ID: number; firstname: string; lastname: string; nickname?: string };

export interface TimelineItemValues {
  noteContent?: string;
  noteDate?: string;
  activityTitle?: string;
  activityDescription?: string;
  activityLocation?: string;
  activityDate?: string;
  activityEndDate?: string;
  activityContacts?: TimelineContact[];
  /** The contact an edited note is about. */
  contactId?: number;
  /** The images as edited, and as they are saved. */
  images?: StagedImage[];
  savedImages?: number[];
}

interface EditTimelineItemDialogProps {
  open: boolean;
  onClose: () => void;
  onSave: () => void | Promise<void>;
  onDelete: () => void;
  type: 'note' | 'activity';
  values: TimelineItemValues;
  onChange: (values: TimelineItemValues) => void;
  dateError?: string;
}

export default function EditTimelineItemDialog({
  open,
  onClose,
  onSave,
  onDelete,
  type,
  values,
  onChange,
  dateError
}: EditTimelineItemDialogProps) {
  const { t } = useTranslation();
  const { confirm, confirmDialog } = useConfirm();
  const participantSearch = useContactSearch(open && type === 'activity');
  // Saving while a circle's contacts are on their way would store the activity without them.
  const [loadingCircle, setLoadingCircle] = useState(false);
  // Uploading images takes a while; saving twice would send them twice.
  const [saving, setSaving] = useState(false);
  // Selected participants stay in the list even when the current search does not match them.
  const selectedContacts = values.activityContacts || [];
  const participantOptions: TimelineContact[] = [
    ...selectedContacts,
    ...participantSearch.options.filter((option) => !selectedContacts.some((c) => c.ID === option.ID)),
  ];

  const handleSave = async () => {
    setSaving(true);
    try {
      await onSave();
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (await confirm({ message: t('contactDetail.confirmDelete'), confirmLabel: t('common.delete'), destructive: true })) {
      onDelete();
    }
  };

  return (
    <AppDialog open={open} onClose={onClose} busy={saving} maxWidth="md" fullWidth>
      <DialogTitle>
        {type === 'note' ? t('contactDetail.editNote') : t('contactDetail.editActivity')}
      </DialogTitle>
      <DialogContent>
        {type === 'note' ? (
          // Edit Note
          <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2, mt: 1 }}>
            <TextField
              fullWidth
              multiline
              rows={6}
              value={values.noteContent || ''}
              onChange={(e) => onChange({ ...values, noteContent: e.target.value })}
              label={t('noteDialog.content')}
              placeholder={t('noteDialog.contentPlaceholder')}
              autoFocus
            />
            <DateField fullWidth value={values.noteDate || ''} onChange={(v) => onChange({ ...values, noteDate: v })} label={t('noteDialog.date')} error={!!dateError} helperText={dateError} />
            <ImageAttachmentField
              value={values.images ?? []}
              onChange={(images) => onChange({ ...values, images })}
              date={values.noteDate}
              contactId={values.contactId}
            />
          </Box>
        ) : (
          // Edit Activity
          <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2, mt: 1 }}>
            <TextField
              fullWidth
              value={values.activityTitle || ''}
              onChange={(e) => onChange({ ...values, activityTitle: e.target.value })}
              label={t('activityDialog.activityTitle')}
              autoFocus
            />
            <TextField
              fullWidth
              multiline
              rows={3}
              value={values.activityDescription || ''}
              onChange={(e) => onChange({ ...values, activityDescription: e.target.value })}
              label={t('activityDialog.description')}
            />
            <TextField
              fullWidth
              value={values.activityLocation || ''}
              onChange={(e) => onChange({ ...values, activityLocation: e.target.value })}
              label={t('activityDialog.location')}
            />
            <ActivityDateFields
              date={values.activityDate || ''}
              endDate={values.activityEndDate || ''}
              onChange={(next) => onChange({ ...values, activityDate: next.date, activityEndDate: next.endDate })}
              dateError={dateError}
            />
            <Autocomplete
              multiple
              options={participantOptions}
              filterOptions={(x) => x}
              loading={participantSearch.loading}
              inputValue={participantSearch.search}
              onInputChange={(_, value) => participantSearch.setSearch(value)}
              isOptionEqualToValue={(option, value) => option.ID === value.ID}
              getOptionLabel={(contact) => contactDisplayName(contact, { nickname: true })}
              value={selectedContacts}
              onChange={(_, newValue) => onChange({ ...values, activityContacts: newValue })}
              renderInput={(params) => (
                <TextField
                  {...params}
                  label={t('activityDialog.contacts')}
                  placeholder={t('activityDialog.selectContacts')}
                />
              )}
              renderValue={(value, getItemProps) =>
                value.map((contact, index) => (
                  <Chip
                    label={contactDisplayName(contact, { nickname: true })}
                    {...getItemProps({ index })}
                    size="small"
                    key={contact.ID}
                  />
                ))
              }
            />
            <AddCircleButton
              onAdd={(added) => onChange({ ...values, activityContacts: addContacts<TimelineContact>(selectedContacts, added) })}
              onLoadingChange={setLoadingCircle}
            />
            <ImageAttachmentField
              value={values.images ?? []}
              onChange={(images) => onChange({ ...values, images })}
              date={values.activityDate}
              endDate={values.activityEndDate}
            />
          </Box>
        )}
      </DialogContent>
      <DialogActions sx={{ justifyContent: 'space-between', px: 3, pb: 2 }}>
        <IconButton 
          color="error"
          onClick={handleDelete}
          disabled={saving}
          title={t('contactDetail.delete')}
        >
          <DeleteIcon />
        </IconButton>
        <Box>
          <Button onClick={onClose} disabled={saving} sx={{ mr: 1 }}>
            {t('contactDetail.cancel')}
          </Button>
          <Button onClick={handleSave} variant="contained" disabled={loadingCircle || saving}>
            {saving ? t('common.saving') : t('contactDetail.save')}
          </Button>
        </Box>
      </DialogActions>
      {confirmDialog}
    </AppDialog>
  );
}
