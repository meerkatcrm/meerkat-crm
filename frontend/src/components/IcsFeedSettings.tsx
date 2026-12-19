import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  CircularProgress,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  IconButton,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import EventIcon from '@mui/icons-material/Event';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import AppDialog from './AppDialog';
import { useConfirm } from './ConfirmDialog';
import { createIcsFeed, revokeIcsFeed } from '../api/icsFeed';
import { useIcsFeed } from '../hooks/useIcsFeed';
import { useSnackbar } from '../context/SnackbarContext';
import { useDateFormat } from '../DateFormatProvider';
import { copyToClipboard } from '../utils/clipboard';
import { getErrorMessage } from '../utils/errorHandler';

// The user's calendar feed: birthdays and reminders as an ICS subscription.
export default function IcsFeedSettings() {
  const { t } = useTranslation();
  const { formatDate, formatDateTime } = useDateFormat();
  const { showSuccess, showError } = useSnackbar();
  const { confirm, confirmDialog } = useConfirm();
  const { data: feed, loading, error, refetch } = useIcsFeed();
  const [busy, setBusy] = useState(false);
  // The URL is known only right after the feed is created or given a new one.
  const [url, setUrl] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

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

  const handleCreate = () =>
    run(async () => {
      setUrl((await createIcsFeed()).url);
      setCopied(false);
    });

  const handleReplace = async () => {
    if (await confirm({ message: t('icsFeed.replaceConfirm'), confirmLabel: t('icsFeed.replace') })) {
      await handleCreate();
    }
  };

  const handleRevoke = async () => {
    if (await confirm({ message: t('icsFeed.revokeConfirm'), confirmLabel: t('icsFeed.revoke'), destructive: true })) {
      await run(async () => {
        await revokeIcsFeed();
        showSuccess(t('icsFeed.revoked'));
      });
    }
  };

  return (
    <Card sx={{ mb: 2 }}>
      <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
        <Box sx={{ display: 'flex', alignItems: 'center', mb: 1 }}>
          <EventIcon sx={{ mr: 1, color: 'text.secondary', fontSize: 20 }} />
          <Typography variant="subtitle1" sx={{ fontWeight: 500 }}>
            {t('icsFeed.title')}
          </Typography>
        </Box>
        <Divider sx={{ mb: 1.5 }} />
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
          {t('icsFeed.description')}
        </Typography>

        {error && <Alert severity="error">{error}</Alert>}
        {!feed && loading && <CircularProgress size={24} />}
        {feed && !error && (
          <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            {feed.enabled ? (
              <>
                <Typography variant="body2">
                  {t('icsFeed.active', { date: feed.created_at ? formatDate(feed.created_at) : '' })}
                </Typography>
                <Typography variant="body2" color="text.secondary" sx={{ mr: 1 }}>
                  {feed.last_fetched_at
                    ? t('icsFeed.lastFetched', { date: formatDateTime(feed.last_fetched_at) })
                    : t('icsFeed.neverFetched')}
                </Typography>
                <Button variant="outlined" size="small" disabled={busy} onClick={handleReplace}>
                  {t('icsFeed.replace')}
                </Button>
                <Button variant="outlined" color="error" size="small" disabled={busy} onClick={handleRevoke}>
                  {t('icsFeed.revoke')}
                </Button>
              </>
            ) : (
              <>
                <Typography variant="body2" sx={{ mr: 1 }}>
                  {t('icsFeed.inactive')}
                </Typography>
                <Button variant="outlined" size="small" disabled={busy} onClick={handleCreate}>
                  {t('icsFeed.create')}
                </Button>
              </>
            )}
          </Stack>
        )}
      </CardContent>

      <AppDialog open={!!url} onClose={() => setUrl(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{t('icsFeed.urlTitle')}</DialogTitle>
        <DialogContent>
          <Alert severity="warning" sx={{ mb: 2 }}>
            {t('icsFeed.urlWarning')}
          </Alert>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <TextField
              value={url || ''}
              fullWidth
              size="small"
              slotProps={{
                input: { readOnly: true },
                htmlInput: { 'aria-label': t('icsFeed.urlTitle'), style: { fontFamily: 'monospace', fontSize: '0.85rem' } },
              }}
            />
            <Tooltip title={copied ? t('icsFeed.copied') : t('icsFeed.copy')}>
              <IconButton
                aria-label={t('icsFeed.copy')}
                color={copied ? 'success' : 'default'}
                onClick={async () => setCopied(!!url && (await copyToClipboard(url)))}
              >
                <ContentCopyIcon />
              </IconButton>
            </Tooltip>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button variant="contained" onClick={() => setUrl(null)}>
            {t('icsFeed.done')}
          </Button>
        </DialogActions>
      </AppDialog>
      {confirmDialog}
    </Card>
  );
}
