import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Box,
  Card,
  CardContent,
  Divider,
  FormControlLabel,
  IconButton,
  Stack,
  Switch,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import SmartToyIcon from '@mui/icons-material/SmartToyOutlined';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import { API_BASE_URL } from '../api/client';
import { getCurrentUser } from '../api/admin';
import { updateMcpEnabled } from '../api/users';
import { useSnackbar } from '../context/SnackbarContext';
import { copyToClipboard } from '../utils/clipboard';
import { getErrorMessage } from '../utils/errorHandler';

// A server URL to copy.
function ServerUrl({ label, path }: { label: string; path: string }) {
  const { t } = useTranslation();
  const { showError } = useSnackbar();
  const [copied, setCopied] = useState(false);
  const copiedTimer = useRef<number | undefined>(undefined);
  const url = new URL(`${API_BASE_URL}${path}`, window.location.origin).href;

  useEffect(() => () => window.clearTimeout(copiedTimer.current), []);

  const handleCopy = async () => {
    if (await copyToClipboard(url)) {
      setCopied(true);
      copiedTimer.current = window.setTimeout(() => setCopied(false), 2000);
    } else {
      showError(t('apiTokens.createdDialog.copyFailed'));
    }
  };

  return (
    <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mt: 1.5 }}>
      <TextField
        label={label}
        value={url}
        fullWidth
        size="small"
        slotProps={{
          input: { readOnly: true },
          htmlInput: { style: { fontFamily: 'monospace', fontSize: '0.85rem' } },
        }}
      />
      <Tooltip title={copied ? t('apiTokens.createdDialog.copied') : t('apiTokens.createdDialog.copy')}>
        <IconButton onClick={handleCopy} color={copied ? 'success' : 'default'}>
          <ContentCopyIcon />
        </IconButton>
      </Tooltip>
    </Stack>
  );
}

// The switch for the MCP server, which is off until the user turns it on, and the URLs
// an AI assistant connects to with one of the user's API tokens: the slim server and
// the full one, which has more tools.
export default function McpSettings() {
  const { t } = useTranslation();
  const { showError } = useSnackbar();
  // null until the setting is loaded: the switch must not show "off" for a server that is on.
  const [enabled, setEnabled] = useState<boolean | null>(null);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    getCurrentUser()
      .then((user) => setEnabled(user.mcp_enabled ?? false))
      .catch((err) => setError(getErrorMessage(err)));
  }, []);

  const handleToggle = async (next: boolean) => {
    setSaving(true);
    try {
      setEnabled(await updateMcpEnabled(next));
    } catch (err) {
      showError(getErrorMessage(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card sx={{ mb: 2 }}>
      <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
        <Box sx={{ display: 'flex', alignItems: 'center', mb: 1 }}>
          <SmartToyIcon sx={{ mr: 1, color: 'text.secondary', fontSize: 20 }} />
          <Typography variant="subtitle1" sx={{ fontWeight: 500 }}>
            {t('mcp.title')}
          </Typography>
        </Box>
        <Divider sx={{ mb: 1.5 }} />
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
          {t('mcp.description')}
        </Typography>

        {error && <Alert severity="error">{error}</Alert>}
        {enabled !== null && (
          <FormControlLabel
            control={
              <Switch size="small" checked={enabled} disabled={saving} onChange={(e) => handleToggle(e.target.checked)} />
            }
            label={t('mcp.enable')}
          />
        )}
        {enabled && (
          <>
            <ServerUrl label={t('mcp.urlLabel')} path="/mcp" />
            <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
              {t('mcp.tokenHint')}
            </Typography>
            <ServerUrl label={t('mcp.fullUrlLabel')} path="/mcp/full" />
            <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
              {t('mcp.fullHint')}
            </Typography>
          </>
        )}
      </CardContent>
    </Card>
  );
}
