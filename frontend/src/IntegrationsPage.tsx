import { useState, useEffect, useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { useDateFormat } from './DateFormatProvider';
import {
  Box,
  Card,
  CardContent,
  Divider,
  Typography,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Paper,
  IconButton,
  Chip,
  CircularProgress,
  Alert,
  Dialog,
  DialogTitle,
  DialogContent,
  DialogActions,
  Button,
  TextField,
  Stack,
  Tooltip,
} from '@mui/material';
import AppDialog from './components/AppDialog';
import { copyToClipboard } from './utils/clipboard';
import AddIcon from '@mui/icons-material/Add';
import KeyIcon from '@mui/icons-material/Key';
import BlockIcon from '@mui/icons-material/Block';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutlined';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import { getApiTokens, createApiToken, revokeApiToken, deleteRevokedApiToken, ApiToken, ApiTokenCreateResponse } from './api/apiTokens';
import { useConfirm } from './components/ConfirmDialog';
import { useSnackbar } from './context/SnackbarContext';
import WebhooksSettings from './components/WebhooksSettings';
import McpSettings from './components/McpSettings';
import PhoneIphoneIcon from '@mui/icons-material/PhoneIphone';
import ContactSyncSettings from './components/ContactSyncSettings';
import CircleFilterSettings from './components/CircleFilterSettings';
import CardDavDeceasedSetting from './components/CardDavDeceasedSetting';
import CalendarSyncSettings from './components/CalendarSyncSettings';
import IcsFeedSettings from './components/IcsFeedSettings';
import ImmichSettings from './components/ImmichSettings';

export default function IntegrationsPage() {
  const { t } = useTranslation();
  const { formatDateTime } = useDateFormat();
  const { showSuccess, showError } = useSnackbar();
  const { confirm, confirmDialog } = useConfirm();

  const [tokens, setTokens] = useState<ApiToken[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  // Create dialog
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [newTokenName, setNewTokenName] = useState('');
  const [createLoading, setCreateLoading] = useState(false);

  // Token display dialog (shown once after creation)
  const [createdToken, setCreatedToken] = useState<ApiTokenCreateResponse | null>(null);
  const [copied, setCopied] = useState(false);

  // Revoke dialog
  const [revokeDialogOpen, setRevokeDialogOpen] = useState(false);
  const [revokingToken, setRevokingToken] = useState<ApiToken | null>(null);
  const [revokeLoading, setRevokeLoading] = useState(false);

  const fetchTokens = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const response = await getApiTokens();
      setTokens(response.tokens);
    } catch (err) {
      setError(err instanceof Error ? err.message : t('apiTokens.loadError'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    fetchTokens();
  }, [fetchTokens]);

  const handleCreate = async () => {
    if (!newTokenName.trim()) return;
    setCreateLoading(true);
    try {
      const result = await createApiToken(newTokenName.trim());
      setCreateDialogOpen(false);
      setNewTokenName('');
      setCreatedToken(result);
      setCopied(false);
      await fetchTokens();
    } catch (err) {
      showError(err instanceof Error ? err.message : t('apiTokens.createError'));
    } finally {
      setCreateLoading(false);
    }
  };

  const handleCopy = async () => {
    if (!createdToken) return;
    if (await copyToClipboard(createdToken.token)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } else {
      showError(t('apiTokens.createdDialog.copyFailed'));
    }
  };

  const handleDelete = async (token: ApiToken) => {
    const message = t('apiTokens.deleteMessage', { name: token.name });
    if (!(await confirm({ message, confirmLabel: t('common.delete'), destructive: true }))) return;
    try {
      await deleteRevokedApiToken(token.id);
      showSuccess(t('apiTokens.deleteSuccess'));
      await fetchTokens();
    } catch (err) {
      showError(err instanceof Error ? err.message : t('apiTokens.deleteError'));
    }
  };

  const handleRevoke = async () => {
    if (!revokingToken) return;
    setRevokeLoading(true);
    try {
      await revokeApiToken(revokingToken.id);
      setRevokeDialogOpen(false);
      setRevokingToken(null);
      showSuccess(t('apiTokens.revokeSuccess'));
      await fetchTokens();
    } catch (err) {
      showError(err instanceof Error ? err.message : t('apiTokens.revokeError'));
    } finally {
      setRevokeLoading(false);
    }
  };

  const formatDate = (dateStr: string | null) => {
    if (!dateStr) return t('apiTokens.neverUsed');
    return formatDateTime(dateStr);
  };

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Typography variant="h5" gutterBottom sx={{ mb: 1.5 }}>
        {t('nav.settings')} › {t('nav.integrations')}
      </Typography>

      <Typography variant="overline" component="h2" sx={{ color: 'text.secondary' }}>
        {t('settings.integrations.sync')}
      </Typography>

      <ContactSyncSettings />

      <CircleFilterSettings filter="carddav" icon={<PhoneIphoneIcon fontSize="inherit" />}>
        <CardDavDeceasedSetting />
      </CircleFilterSettings>

      <CalendarSyncSettings />

      <IcsFeedSettings />

      <ImmichSettings />

      <Typography variant="overline" component="h2" sx={{ color: 'text.secondary' }}>
        {t('settings.integrations.developer')}
      </Typography>

      <Card sx={{ mb: 2 }}>
        <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
          <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, alignItems: 'center', justifyContent: 'space-between', mb: 1 }}>
            <Box sx={{ display: 'flex', alignItems: 'center' }}>
              <KeyIcon sx={{ mr: 1, color: 'text.secondary', fontSize: 20 }} />
              <Typography variant="subtitle1" sx={{ fontWeight: 500 }}>
                {t('apiTokens.title')}
              </Typography>
            </Box>
            <Button
              variant="outlined"
              size="small"
              startIcon={<AddIcon />}
              onClick={() => setCreateDialogOpen(true)}
            >
              {t('apiTokens.createButton')}
            </Button>
          </Box>
          <Divider sx={{ mb: 1.5 }} />

          {loading && <CircularProgress />}
          {error && <Alert severity="error">{error}</Alert>}

          {!loading && !error && (
            <TableContainer component={Paper} variant="outlined">
              <Table>
                <TableHead>
                  <TableRow>
                    <TableCell>{t('apiTokens.columns.name')}</TableCell>
                    <TableCell>{t('apiTokens.columns.created')}</TableCell>
                    <TableCell>{t('apiTokens.columns.lastUsed')}</TableCell>
                    <TableCell>{t('apiTokens.columns.status')}</TableCell>
                    <TableCell>{t('apiTokens.columns.actions')}</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {tokens.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={5} align="center">
                        <Typography sx={{
                          color: "text.secondary"
                        }}>{t('apiTokens.noTokens')}</Typography>
                      </TableCell>
                    </TableRow>
                  ) : (
                    tokens.map((token) => (
                      <TableRow key={token.id}>
                        <TableCell>{token.name}</TableCell>
                        <TableCell>{formatDateTime(token.created_at)}</TableCell>
                        <TableCell>{formatDate(token.last_used_at)}</TableCell>
                        <TableCell>
                          {token.revoked_at ? (
                            <Chip label={t('apiTokens.revoked')} color="error" size="small" />
                          ) : (
                            <Chip label={t('apiTokens.active')} color="success" size="small" />
                          )}
                        </TableCell>
                        <TableCell>
                          {token.revoked_at && (
                            <Tooltip title={t('common.delete')}>
                              <IconButton size="small" aria-label={t('common.delete')} onClick={() => handleDelete(token)}>
                                <DeleteOutlineIcon fontSize="small" />
                              </IconButton>
                            </Tooltip>
                          )}
                          {!token.revoked_at && (
                            <Tooltip title={t('apiTokens.revokeDialog.title')}>
                              <IconButton
                                size="small"
                                color="error"
                                onClick={() => { setRevokingToken(token); setRevokeDialogOpen(true); }}
                              >
                                <BlockIcon fontSize="small" />
                              </IconButton>
                            </Tooltip>
                          )}
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          )}
        </CardContent>
      </Card>

      <McpSettings />

      <WebhooksSettings />

      {confirmDialog}

      {/* Create dialog */}
      <AppDialog open={createDialogOpen} onClose={() => setCreateDialogOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t('apiTokens.createDialog.title')}</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            label={t('apiTokens.createDialog.nameLabel')}
            value={newTokenName}
            onChange={(e) => setNewTokenName(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Enter') handleCreate(); }}
            fullWidth
            margin="normal"
            slotProps={{
              htmlInput: { maxLength: 100 }
            }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCreateDialogOpen(false)} disabled={createLoading}>
            {t('common.cancel')}
          </Button>
          <Button variant="contained" onClick={handleCreate} disabled={createLoading || !newTokenName.trim()}>
            {t('apiTokens.createDialog.createButton')}
          </Button>
        </DialogActions>
      </AppDialog>

      {/* Token created dialog */}
      <Dialog open={!!createdToken} onClose={() => setCreatedToken(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{t('apiTokens.createdDialog.title')}</DialogTitle>
        <DialogContent>
          <Alert severity="warning" sx={{ mb: 2 }}>
            {t('apiTokens.createdDialog.warning')}
          </Alert>
          <Stack direction="row" spacing={1} sx={{
            alignItems: "center"
          }}>
            <TextField
              value={createdToken?.token || ''}
              fullWidth
              size="small"
              slotProps={{
                input: { readOnly: true },
                htmlInput: { style: { fontFamily: 'monospace', fontSize: '0.85rem' } }
              }} />
            <Tooltip title={copied ? t('apiTokens.createdDialog.copied') : t('apiTokens.createdDialog.copy')}>
              <IconButton onClick={handleCopy} color={copied ? 'success' : 'default'}>
                <ContentCopyIcon />
              </IconButton>
            </Tooltip>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button variant="contained" onClick={() => setCreatedToken(null)}>
            {t('apiTokens.createdDialog.done')}
          </Button>
        </DialogActions>
      </Dialog>

      {/* Revoke confirmation dialog */}
      <Dialog open={revokeDialogOpen} onClose={() => setRevokeDialogOpen(false)}>
        <DialogTitle>{t('apiTokens.revokeDialog.title')}</DialogTitle>
        <DialogContent>
          <Typography>
            {t('apiTokens.revokeDialog.message', { name: revokingToken?.name || '' })}
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRevokeDialogOpen(false)} disabled={revokeLoading}>
            {t('common.cancel')}
          </Button>
          <Button variant="contained" color="error" onClick={handleRevoke} disabled={revokeLoading}>
            {t('apiTokens.revokeDialog.confirm')}
          </Button>
        </DialogActions>
      </Dialog>
    </Box>
  );
}
