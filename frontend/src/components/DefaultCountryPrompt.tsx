import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material';
import { getCurrentUser } from '../api/admin';
import { useSnackbar } from '../context/SnackbarContext';
import { getDefaultCountry, updateDefaultCountry } from '../api/users';
import { browserCountry } from '../utils/phoneCountry';
import DefaultCountrySelect from './DefaultCountrySelect';

// Asks, once, which country numbers written without "+" are from.
export default function DefaultCountryPrompt() {
  const { t } = useTranslation();
  const { showError } = useSnackbar();
  const [open, setOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  // After a failed save the user may put the question off, or the app stays blocked.
  const [failed, setFailed] = useState(false);
  const [country, setCountry] = useState('');

  useEffect(() => {
    const ask = async () => {
      if ((await getCurrentUser()).default_country !== null) return;
      // The browser's region may be one the server rejects, such as "419".
      const { countries } = await getDefaultCountry();
      const proposed = browserCountry();
      setCountry(countries.includes(proposed) ? proposed : '');
      setOpen(true);
    };
    ask().catch(console.error);
  }, []);

  const save = async (code: string) => {
    setSaving(true);
    try {
      await updateDefaultCountry(code);
      setOpen(false);
    } catch (error) {
      console.error('Failed to set the default country:', error);
      showError(t('settings.defaultCountry.saveError'));
      setFailed(true);
    } finally {
      setSaving(false);
    }
  };

  if (!open) return null;
  const dismiss = failed && !saving ? () => setOpen(false) : undefined;
  return (
    <Dialog open fullWidth maxWidth="xs" onClose={dismiss}>
      <DialogTitle>{t('settings.defaultCountry.prompt')}</DialogTitle>
      <DialogContent>
        <Typography variant="body2" sx={{ mb: 2 }}>{t('settings.defaultCountry.description')}</Typography>
        <DefaultCountrySelect value={country || null} onChange={setCountry} />
      </DialogContent>
      <DialogActions>
        {failed && <Button disabled={saving} onClick={dismiss}>{t('common.close')}</Button>}
        <Button disabled={saving} onClick={() => save('')}>{t('settings.defaultCountry.none')}</Button>
        <Button variant="contained" disabled={saving || !country} onClick={() => save(country)}>{t('common.confirm')}</Button>
      </DialogActions>
    </Dialog>
  );
}
