import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Alert, Box, Button, Card, CircularProgress, Divider, Stack, Typography } from '@mui/material';
import BackupIcon from '@mui/icons-material/Backup';
import DeleteIcon from '@mui/icons-material/Delete';
import DownloadIcon from '@mui/icons-material/Download';
import { Backup, backupDownloadUrl, createBackup, deleteBackup } from './api/backups';
import { isAdmin } from './auth';
import { useConfirm } from './components/ConfirmDialog';
import { useBackups } from './hooks/useBackups';
import { useSnackbar } from './context/SnackbarContext';
import { useDateFormat } from './DateFormatProvider';
import { getErrorMessage } from './utils/errorHandler';

function formatSize(bytes: number): string {
  const units = ['B', 'KB', 'MB', 'GB'];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
}

export default function BackupsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { showSuccess, showError } = useSnackbar();
  const { formatDateTime } = useDateFormat();
  const { confirm, confirmDialog } = useConfirm();
  const { data, loading, error, refetch } = useBackups();
  const backups = data?.backups ?? [];
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!isAdmin()) {
      navigate('/');
    }
  }, [navigate]);

  // Runs one change to the backups, reports it, and reloads the list.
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

  const handleDelete = async (backup: Backup) => {
    const message = t('backups.deleteConfirm', { date: formatDateTime(backup.created_at) });
    if (await confirm({ message, confirmLabel: t('backups.delete'), destructive: true })) {
      await run(() => deleteBackup(backup.id), t('backups.deleted'));
    }
  };

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Stack direction="row" spacing={2} sx={{ alignItems: 'center', justifyContent: 'space-between', mb: 2 }}>
        <Typography variant="h5">{t('backups.title')}</Typography>
        <Button
          variant="contained"
          startIcon={busy ? <CircularProgress size={18} color="inherit" /> : <BackupIcon />}
          disabled={busy || !data}
          onClick={() => run(createBackup, t('backups.created'))}
          sx={{ whiteSpace: 'nowrap' }}
        >
          {t('backups.create')}
        </Button>
      </Stack>

      <Alert severity="warning" sx={{ mb: 2 }}>
        {t('backups.warning')}
      </Alert>
      {/* The schedule is the server's setting: say nothing until it is known. */}
      {data && (
        <Typography sx={{ color: 'text.secondary', mb: 2 }}>
          {data.enabled ? t('backups.scheduleOn', { time: data.time, timezone: data.timezone }) : t('backups.scheduleOff')}{' '}
          {t('backups.kept', { count: data.retention_count })} {t('backups.location', { directory: data.directory })}
        </Typography>
      )}

      {error && <Alert severity="error">{error}</Alert>}
      {loading && backups.length === 0 && <CircularProgress />}
      {!loading && !error && backups.length === 0 && <Alert severity="info">{t('backups.empty')}</Alert>}

      {backups.length > 0 && (
        <Card variant="outlined">
          <Stack divider={<Divider />}>
            {backups.map((backup) => (
              <Stack
                key={backup.id}
                direction={{ xs: 'column', sm: 'row' }}
                spacing={1.5}
                sx={{ alignItems: { sm: 'center' }, p: 1.5 }}
              >
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Typography>{formatDateTime(backup.created_at)}</Typography>
                  <Typography variant="body2" noWrap sx={{ color: 'text.secondary' }}>
                    {backup.name} · {formatSize(backup.size)}
                  </Typography>
                </Box>
                <Stack direction="row" spacing={1}>
                  {/* A link, not a fetch: the browser saves the file as it arrives. */}
                  <Button component="a" href={backupDownloadUrl(backup.id)} download={backup.name} startIcon={<DownloadIcon />}>
                    {t('backups.download')}
                  </Button>
                  <Button color="error" startIcon={<DeleteIcon />} disabled={busy} onClick={() => handleDelete(backup)}>
                    {t('backups.delete')}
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
