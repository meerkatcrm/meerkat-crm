import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  CircularProgress,
  Divider,
  FormControlLabel,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@mui/material';
import PhotoLibraryIcon from '@mui/icons-material/PhotoLibrary';
import SyncIcon from '@mui/icons-material/Sync';
import { useConfirm } from './ConfirmDialog';
import { deleteImmichConnection, saveImmichConnection, startImmichSync } from '../api/immich';
import { useImmichConnection } from '../hooks/useImmichConnection';
import { useSnackbar } from '../context/SnackbarContext';
import { useDateFormat } from '../DateFormatProvider';
import { getErrorMessage } from '../utils/errorHandler';

// The connection to the user's Immich server, whose people give contacts their
// photos and birthdays.
export default function ImmichSettings() {
  const { t } = useTranslation();
  const { formatDateTime } = useDateFormat();
  const { showSuccess, showError } = useSnackbar();
  const { confirm, confirmDialog } = useConfirm();
  const { data: connection, loading, error, refetch } = useImmichConnection();
  const [busy, setBusy] = useState(false);
  const [baseUrl, setBaseUrl] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [changingKey, setChangingKey] = useState(false);

  const run = async (action: () => Promise<void>) => {
    setBusy(true);
    try {
      await action();
    } catch (err) {
      showError(getErrorMessage(err));
    } finally {
      await refetch();
      setBusy(false);
    }
  };

  const handleConnect = () =>
    run(async () => {
      await saveImmichConnection({ base_url: baseUrl.trim(), api_key: apiKey.trim() });
      setApiKey('');
      showSuccess(t('immich.connected'));
    });

  // An empty key keeps the stored one.
  const handlePushBirthdays = (pushBirthdays: boolean) =>
    run(async () => {
      if (connection) await saveImmichConnection({ base_url: connection.base_url, push_birthdays: pushBirthdays });
    });

  // A new key for the same server keeps the contacts' links, which disconnecting would not.
  const handleChangeKey = () =>
    run(async () => {
      if (!connection) return;
      await saveImmichConnection({
        base_url: connection.base_url,
        api_key: apiKey.trim(),
        push_birthdays: connection.push_birthdays,
      });
      setApiKey('');
      setChangingKey(false);
      showSuccess(t('immich.keyChanged'));
    });

  const stopChangingKey = () => {
    setApiKey('');
    setChangingKey(false);
  };

  const handleDisconnect = async () => {
    if (await confirm({ message: t('immich.disconnectConfirm'), confirmLabel: t('immich.disconnect'), destructive: true })) {
      await run(async () => {
        await deleteImmichConnection();
        showSuccess(t('immich.disconnected'));
      });
    }
  };

  const syncing = connection?.sync_running ?? false;
  const stats = connection?.last_sync_stats;

  return (
    <Card sx={{ mb: 2 }}>
      <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
        <Box sx={{ display: 'flex', alignItems: 'center', mb: 1 }}>
          <PhotoLibraryIcon sx={{ mr: 1, color: 'text.secondary', fontSize: 20 }} />
          <Typography variant="subtitle1" sx={{ fontWeight: 500 }}>
            {t('immich.title')}
          </Typography>
        </Box>
        <Divider sx={{ mb: 1.5 }} />
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
          {t('immich.description')}
        </Typography>

        {error && <Alert severity="error">{error}</Alert>}
        {!connection && loading && <CircularProgress size={24} />}
        {connection && !error && !connection.connected && (
          <Stack spacing={1.5} sx={{ maxWidth: 480 }}>
            <TextField
              label={t('immich.url')}
              placeholder="https://immich.example.com"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              size="small"
            />
            <TextField
              label={t('immich.apiKey')}
              helperText={t('immich.apiKeyHelp')}
              type="password"
              autoComplete="off"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              size="small"
            />
            <Box>
              <Button
                variant="contained"
                size="small"
                disabled={busy || !baseUrl.trim() || !apiKey.trim()}
                onClick={handleConnect}
              >
                {t('immich.connect')}
              </Button>
            </Box>
          </Stack>
        )}
        {connection && !error && connection.connected && (
          <Stack spacing={1}>
            <Typography variant="body2">{t('immich.connectedTo', { url: connection.base_url })}</Typography>
            {connection.last_sync_error && (
              <Alert severity="error" sx={{ py: 0 }}>
                {t('immich.syncError', { error: connection.last_sync_error })}
              </Alert>
            )}
            {connection.last_synced_at && (
              <Typography variant="body2" color="text.secondary">
                {t('immich.lastSynced', { date: formatDateTime(connection.last_synced_at) })}
                {stats &&
                  ' ' +
                    t('immich.syncStats', {
                      linked: stats.linked,
                      photos: stats.photos,
                      birthdays: stats.birthdays_imported,
                      exported: stats.birthdays_exported,
                    })}
              </Typography>
            )}
            <FormControlLabel
              control={
                <Switch
                  size="small"
                  checked={connection.push_birthdays}
                  disabled={busy || syncing}
                  onChange={(e) => handlePushBirthdays(e.target.checked)}
                />
              }
              label={<Typography variant="body2">{t('immich.pushBirthdays')}</Typography>}
            />
            <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
              <Button
                variant="contained"
                size="small"
                startIcon={syncing ? <CircularProgress size={16} color="inherit" /> : <SyncIcon />}
                disabled={busy || syncing}
                onClick={() => run(startImmichSync)}
              >
                {syncing ? t('immich.syncing') : t('immich.sync')}
              </Button>
              <Button variant="outlined" size="small" disabled={busy || syncing || changingKey} onClick={() => setChangingKey(true)}>
                {t('immich.changeKey')}
              </Button>
              <Button variant="outlined" color="error" size="small" disabled={busy || syncing} onClick={handleDisconnect}>
                {t('immich.disconnect')}
              </Button>
            </Stack>
            {changingKey && (
              <Stack spacing={1} sx={{ maxWidth: 480, pt: 0.5 }}>
                <TextField
                  label={t('immich.newApiKey')}
                  helperText={t('immich.apiKeyHelp')}
                  type="password"
                  autoComplete="off"
                  autoFocus
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                  size="small"
                />
                <Stack direction="row" spacing={1}>
                  <Button variant="contained" size="small" disabled={busy || !apiKey.trim()} onClick={handleChangeKey}>
                    {t('common.save')}
                  </Button>
                  <Button size="small" disabled={busy} onClick={stopChangingKey}>
                    {t('common.cancel')}
                  </Button>
                </Stack>
              </Stack>
            )}
          </Stack>
        )}
      </CardContent>
      {confirmDialog}
    </Card>
  );
}
