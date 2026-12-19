import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Avatar,
  Box,
  Button,
  Card,
  CircularProgress,
  Divider,
  Stack,
  Typography,
} from '@mui/material';
import ArrowBackIcon from '@mui/icons-material/ArrowBack';
import DeleteForeverIcon from '@mui/icons-material/DeleteForever';
import RestoreFromTrashIcon from '@mui/icons-material/RestoreFromTrash';
import { emptyTrash, purgeTrashedContact, restoreTrashedContact, TrashedContact } from './api/trash';
import { useConfirm } from './components/ConfirmDialog';
import { useTrash } from './hooks/useTrash';
import { useSnackbar } from './context/SnackbarContext';
import { useDateFormat } from './DateFormatProvider';
import { getErrorMessage } from './utils/errorHandler';
import { contactDisplayName, contactInitial } from './utils/contactName';

export default function TrashPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { showSuccess, showError } = useSnackbar();
  const { formatInstantDate } = useDateFormat();
  const { confirm, confirmDialog } = useConfirm();
  const { data: trash, loading, error, refetch } = useTrash();
  const contacts = trash?.contacts ?? [];
  const [busy, setBusy] = useState(false);

  // Runs one change to the trash, reports it, and reloads the list.
  const run = async (action: () => Promise<unknown>, done: string) => {
    setBusy(true);
    try {
      await action();
      showSuccess(done);
    } catch (err) {
      showError(getErrorMessage(err));
    } finally {
      // Still busy while the list reloads: its buttons act on rows that may be gone.
      await refetch();
      setBusy(false);
    }
  };

  const handleRestore = (contact: TrashedContact) => {
    const name = contactDisplayName(contact, { nickname: true });
    return run(() => restoreTrashedContact(contact.ID), t('trash.restored', { name }));
  };

  const handlePurge = async (contact: TrashedContact) => {
    const name = contactDisplayName(contact, { nickname: true });
    if (await confirm({ message: t('trash.purgeConfirm', { name }), confirmLabel: t('trash.purge'), destructive: true })) {
      await run(() => purgeTrashedContact(contact.ID), t('trash.purged', { name }));
    }
  };

  const handleEmpty = async () => {
    const message = t('trash.emptyConfirm', { count: contacts.length });
    if (await confirm({ message, confirmLabel: t('trash.emptyButton'), destructive: true })) {
      await run(emptyTrash, t('trash.emptied'));
    }
  };

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Button startIcon={<ArrowBackIcon />} onClick={() => navigate('/contacts')} sx={{ mb: 1 }}>
        {t('contacts.title')}
      </Button>
      <Stack direction="row" spacing={2} sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
        <Typography variant="h5">{t('trash.title')}</Typography>
        <Button
          variant="outlined"
          color="error"
          startIcon={<DeleteForeverIcon />}
          disabled={busy || contacts.length === 0}
          onClick={handleEmpty}
          sx={{ whiteSpace: 'nowrap' }}
        >
          {t('trash.emptyButton')}
        </Button>
      </Stack>
      {/* How long contacts stay is the server's setting: say nothing until it is known. */}
      <Typography sx={{ color: 'text.secondary', mt: 1, mb: 2, minHeight: '1.5em' }}>
        {trash &&
          (trash.retention_days > 0
            ? t('trash.description', { count: trash.retention_days })
            : t('trash.descriptionKept'))}
      </Typography>

      {error && <Alert severity="error">{error}</Alert>}
      {loading && contacts.length === 0 && <CircularProgress />}
      {!loading && !error && contacts.length === 0 && <Alert severity="info">{t('trash.empty')}</Alert>}

      {contacts.length > 0 && (
        <Card variant="outlined">
          <Stack divider={<Divider />}>
            {contacts.map((contact) => (
              <Stack
                key={contact.ID}
                direction={{ xs: 'column', sm: 'row' }}
                spacing={1.5}
                sx={{ alignItems: { sm: 'center' }, p: 1.5 }}
              >
                <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', flex: 1, minWidth: 0 }}>
                  <Avatar>{contactInitial(contact)}</Avatar>
                  <Box sx={{ minWidth: 0 }}>
                    <Typography noWrap>{contactDisplayName(contact, { nickname: true })}</Typography>
                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                      {t('trash.deletedOn', { date: formatInstantDate(contact.deleted_at) })}
                      {contact.purge_at && ` · ${t('trash.purgedOn', { date: formatInstantDate(contact.purge_at) })}`}
                    </Typography>
                  </Box>
                </Stack>
                <Stack direction="row" spacing={1}>
                  <Button startIcon={<RestoreFromTrashIcon />} disabled={busy} onClick={() => handleRestore(contact)}>
                    {t('trash.restore')}
                  </Button>
                  <Button color="error" startIcon={<DeleteForeverIcon />} disabled={busy} onClick={() => handlePurge(contact)}>
                    {t('trash.purge')}
                  </Button>
                </Stack>
              </Stack>
            ))}
          </Stack>
        </Card>
      )}
      {confirmDialog}
    </Box>
  );
}
