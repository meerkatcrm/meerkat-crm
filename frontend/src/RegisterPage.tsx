import { useState } from 'react';
import { API_BASE_URL, apiFetch, parseErrorResponse } from './api/client';
import { Link, useNavigate } from 'react-router-dom';
import { useAuthConfig } from './hooks/useAuthConfig';
import { useTranslation } from 'react-i18next';
import {
  Box,
  TextField,
  Button,
  Typography,
  Alert,
  Paper,
  Stack
} from '@mui/material';

export default function RegisterPage() {
  const { t } = useTranslation();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [username, setUsername] = useState('');
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();
  const { data: authConfig, loading: authConfigLoading } = useAuthConfig();

  // Shown as soon as the second entry differs, and no account is made with a
  // password that was typed only once and perhaps mistyped.
  const mismatch = confirmPassword !== '' && confirmPassword !== password;

  const handleSubmit = async (e: React.SubmitEvent) => {
    e.preventDefault();
    if (password !== confirmPassword) {
      return;
    }
    setLoading(true);
    setError('');
    setSuccess('');
    try {
      const response = await apiFetch(`${API_BASE_URL}/register`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ email, password, username }),
        skipAuthRedirect: true,
      });
      if (!response.ok) {
        throw new Error((await parseErrorResponse(response, t('register.registrationFailed'))).message);
      }
      setSuccess(t('register.registrationSuccess'));
      setTimeout(() => navigate('/login'), 1500);
    } catch (err) {
      const errorMessage = err instanceof Error ? err.message : t('register.registrationFailed');
      setError(errorMessage);
    } finally {
      setLoading(false);
    }
  };

  return (
    <Box sx={{ maxWidth: 400, mx: 'auto', mt: 8 }}>
      <Paper sx={{ p: 4 }}>
        <Typography variant="h5" sx={{
          mb: 2
        }}>{t('register.title')}</Typography>
        {!authConfigLoading && !authConfig.registrationEnabled ? (
          <Stack spacing={2}>
            <Alert severity="info">{t('register.disabled')}</Alert>
            <Button component={Link} to="/login" variant="contained" color="primary">
              {t('register.backToLogin')}
            </Button>
          </Stack>
        ) : (
          <form onSubmit={handleSubmit}>
            <Stack spacing={2}>
              <TextField
                label={t('register.username')}
                value={username}
                onChange={e => setUsername(e.target.value)}
                required
                fullWidth
              />
              <TextField
                label={t('register.email')}
                type="email"
                value={email}
                onChange={e => setEmail(e.target.value)}
                required
                fullWidth
              />
              <TextField
                label={t('register.password')}
                type="password"
                value={password}
                onChange={e => setPassword(e.target.value)}
                helperText={t('register.passwordHint')}
                autoComplete="new-password"
                required
                fullWidth
              />
              <TextField
                label={t('register.confirmPassword')}
                type="password"
                value={confirmPassword}
                onChange={e => setConfirmPassword(e.target.value)}
                error={mismatch}
                helperText={mismatch ? t('passwordReset.validation.passwordMismatch') : undefined}
                autoComplete="new-password"
                required
                fullWidth
              />
              {error && <Alert severity="error">{error}</Alert>}
              {success && <Alert severity="success">{success}</Alert>}
              <Button type="submit" variant="contained" color="primary" disabled={loading}>
                {loading ? t('register.registering') : t('register.registerButton')}
              </Button>
            </Stack>
          </form>
        )}
      </Paper>
    </Box>
  );
}
