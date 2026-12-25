import { useEffect, useRef, useState } from 'react';
import { loginUser, isAuthenticated, API_BASE_URL } from './auth';
import { ApiError } from './api/client';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { applyUserPreferences } from './utils/userPreferences';
import {
  Box,
  TextField,
  Button,
  Typography,
  Alert,
  Paper,
  Stack,
  Divider
} from '@mui/material';
import ForgotPasswordDialog from './components/ForgotPasswordDialog';
import { useAuthConfig } from './hooks/useAuthConfig';

type LoginPageProps = {
  setToken?: (token: string | null) => void;
};

const OIDC_ERROR_MAP: Record<string, string> = {
  oidc_denied: 'login.oidcDenied',
  oidc_no_account: 'login.oidcNoAccount',
  oidc_error: 'login.oidcError',
};

export default function LoginPage({ setToken }: LoginPageProps) {
  const { t } = useTranslation();
  const [searchParams, setSearchParams] = useSearchParams();
  const [identifier, setIdentifier] = useState(searchParams.get('username') || '');
  const [password, setPassword] = useState('');
  // A password in the link is for the public demo only (its "try it" link), and
  // never stays in the address bar, from where it reaches history and referrers.
  const linkedPassword = useRef(searchParams.get('password'));
  useEffect(() => {
    if (!searchParams.has('password')) return;
    const rest = new URLSearchParams(searchParams);
    rest.delete('password');
    setSearchParams(rest, { replace: true });
  }, [searchParams, setSearchParams]);
  const [error, setError] = useState(() => {
    const oidcError = searchParams.get('error');
    return oidcError && OIDC_ERROR_MAP[oidcError] ? t(OIDC_ERROR_MAP[oidcError]) : '';
  });
  const [loading, setLoading] = useState(false);
  const [forgotOpen, setForgotOpen] = useState(false);
  const navigate = useNavigate();
  const { data: authConfig } = useAuthConfig();
  useEffect(() => {
    if (authConfig.demoMode && linkedPassword.current) {
      setPassword(linkedPassword.current);
      linkedPassword.current = null;
    }
  }, [authConfig.demoMode]);

  // Why the server refused the sign-in. A lock is named with its length: until it
  // ends the correct password is refused too, which "Login failed" does not say.
  const loginError = (err: unknown): string => {
    if (!(err instanceof ApiError)) {
      return err instanceof Error ? err.message : t('login.loginFailed');
    }
    if (err.status !== 429) {
      return t('login.loginFailed');
    }
    const seconds = Number(err.details?.retry_after);
    return seconds > 0
      ? t('login.locked', { count: Math.ceil(seconds / 60) })
      : t('login.tooManyAttempts');
  };

  const handleSubmit = async (e: React.SubmitEvent) => {
    e.preventDefault();
    setLoading(true);
    setError('');
    try {
      const preferences = await loginUser(identifier, password);
      // Signal that user is now authenticated (token is in httpOnly cookie)
      if (setToken) setToken(isAuthenticated() ? 'authenticated' : null);

      // Sync language and date format preferences from backend
      applyUserPreferences(preferences);

      navigate('/');
    } catch (err) {
      setError(loginError(err));
    } finally {
      setLoading(false);
    }
  };

  return (
    <Box sx={{ maxWidth: 400, mx: 'auto', mt: 8 }}>
      <Paper sx={{ p: 4 }}>
        <Box sx={{ display: 'flex', justifyContent: 'center' }}>
          <Box
            component="img"
            src="/meerkat-crm-logo.svg"
            alt="Meerkat CRM"
            sx={{ width: 150, height: 'auto' }}
          />
        </Box>
        <Typography variant="h5" sx={{
          mb: 2
        }}>{t('login.title')}</Typography>
        <Stack spacing={2}>
          {authConfig.passwordLoginEnabled && (
            <form onSubmit={handleSubmit}>
              <Stack spacing={2}>
                <TextField
                  label={t('login.identifier')}
                  type="text"
                  value={identifier}
                  onChange={e => setIdentifier(e.target.value)}
                  required
                  fullWidth
                />
                <TextField
                  label={t('login.password')}
                  type="password"
                  value={password}
                  onChange={e => setPassword(e.target.value)}
                  required
                  fullWidth
                />
                {error && <Alert severity="error">{error}</Alert>}
                <Button type="submit" variant="contained" color="primary" disabled={loading}>
                  {loading ? t('login.loggingIn') : t('login.loginButton')}
                </Button>
                <Button variant="text" color="secondary" onClick={() => setForgotOpen(true)}>
                  {t('login.forgotPassword')}
                </Button>
                {authConfig.registrationEnabled && (
                  <Button component={Link} to="/register" color="secondary" variant="text">
                    {t('login.noAccount')}
                  </Button>
                )}
              </Stack>
            </form>
          )}
          {!authConfig.passwordLoginEnabled && error && <Alert severity="error">{error}</Alert>}
          {authConfig.oidcEnabled && (
            <>
              {authConfig.passwordLoginEnabled && <Divider>{t('login.orSeparator')}</Divider>}
              <Button
                variant={authConfig.passwordLoginEnabled ? 'outlined' : 'contained'}
                color="primary"
                onClick={() => { window.location.href = `${API_BASE_URL}/auth/oidc/login`; }}
              >
                {t('login.ssoButton', { provider: authConfig.oidcProviderName })}
              </Button>
            </>
          )}
        </Stack>
      </Paper>
      {authConfig.passwordLoginEnabled && <ForgotPasswordDialog open={forgotOpen} onClose={() => setForgotOpen(false)} />}
    </Box>
  );
}
