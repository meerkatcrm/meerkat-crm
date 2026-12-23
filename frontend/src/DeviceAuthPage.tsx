import { useEffect, useState, SubmitEvent } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Alert, Box, Button, CircularProgress, Paper, Stack, TextField, Typography } from '@mui/material';
import { decideDeviceAuth, getDeviceAuthRequest } from './api/deviceAuth';

type State =
  | { step: 'enter'; notFound?: boolean }
  | { step: 'loading' }
  | { step: 'confirm'; name: string; error?: boolean }
  | { step: 'approve' | 'deny' };

// The app shows the code as BCDF-GHJK; the user may have typed it in any case, without the dash.
const asShownInApp = (code: string) => code.toUpperCase().replace(/[^A-Z]/g, '').replace(/^(.{4})(.+)$/, '$1-$2');

// Where a signed-in user approves a native app's sign-in. The app sent them here with a
// short code; approving lets the app fetch an API token for this account.
export default function DeviceAuthPage() {
  const { t } = useTranslation();
  const [searchParams, setSearchParams] = useSearchParams();
  const userCode = searchParams.get('user_code') ?? '';
  const [typed, setTyped] = useState('');
  const [state, setState] = useState<State>({ step: userCode ? 'loading' : 'enter' });
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!userCode) {
      setState({ step: 'enter' });
      return;
    }
    let stale = false;
    setState({ step: 'loading' });
    getDeviceAuthRequest(userCode)
      .then((request) => !stale && setState({ step: 'confirm', name: request.name }))
      .catch(() => !stale && setState({ step: 'enter', notFound: true }));
    return () => {
      stale = true;
    };
  }, [userCode]);

  const submitCode = (e: SubmitEvent) => {
    e.preventDefault();
    if (typed.trim()) setSearchParams({ user_code: typed.trim() });
  };

  const decide = async (decision: 'approve' | 'deny') => {
    if (state.step !== 'confirm') return;
    setSubmitting(true);
    try {
      await decideDeviceAuth(userCode, decision);
      setState({ step: decision });
    } catch {
      setState({ ...state, error: true });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Box sx={{ maxWidth: 520, mx: 'auto', mt: 4 }}>
      <Paper sx={{ p: 3 }}>
        <Stack spacing={2}>
          <Typography variant="h5" component="h1">{t('deviceAuth.title')}</Typography>

          {state.step === 'loading' && <CircularProgress sx={{ alignSelf: 'center' }} />}

          {state.step === 'enter' && (
            <form onSubmit={submitCode}>
              <Stack spacing={2}>
                {state.notFound && <Alert severity="error">{t('deviceAuth.notFound')}</Alert>}
                <Typography>{t('deviceAuth.enterCode')}</Typography>
                <TextField
                  label={t('deviceAuth.code')}
                  value={typed}
                  onChange={(e) => setTyped(e.target.value)}
                  autoFocus
                  autoComplete="off"
                  fullWidth
                />
                <Button type="submit" variant="contained" disabled={!typed.trim()}>{t('common.continue')}</Button>
              </Stack>
            </form>
          )}

          {state.step === 'confirm' && (
            <>
              <Typography>{t('deviceAuth.request')}</Typography>
              <Typography variant="h6" component="p" sx={{ overflowWrap: 'anywhere' }}>{state.name}</Typography>
              <Typography color="text.secondary">{t('deviceAuth.checkCode', { code: asShownInApp(userCode) })}</Typography>
              <Alert severity="warning">{t('deviceAuth.warning')}</Alert>
              {state.error && <Alert severity="error">{t('deviceAuth.failed')}</Alert>}
              <Stack direction="row" spacing={2} sx={{ justifyContent: 'flex-end' }}>
                <Button onClick={() => decide('deny')} disabled={submitting}>{t('deviceAuth.deny')}</Button>
                <Button variant="contained" onClick={() => decide('approve')} disabled={submitting}>
                  {t('deviceAuth.approve')}
                </Button>
              </Stack>
            </>
          )}

          {state.step === 'approve' && (
            <>
              <Alert severity="success">{t('deviceAuth.approved')}</Alert>
              <Button component={Link} to="/settings/integrations" sx={{ alignSelf: 'flex-start' }}>{t('deviceAuth.manage')}</Button>
            </>
          )}
          {state.step === 'deny' && <Alert severity="info">{t('deviceAuth.denied')}</Alert>}
        </Stack>
      </Paper>
    </Box>
  );
}
