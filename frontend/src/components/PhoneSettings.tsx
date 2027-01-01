import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { MenuItem, Stack, TextField } from '@mui/material';
import { getCurrentUser } from '../api/admin';
import { updatePhoneSettings } from '../api/users';
import { useSnackbar } from '../context/SnackbarContext';
import { getErrorMessage } from '../utils/errorHandler';

// The select's own value for "none", which the server holds as "".
const NONE = 'none';

// How phone numbers are read and synced. Saves at once.
export default function PhoneSettings() {
  const { t, i18n } = useTranslation();
  const { showError } = useSnackbar();
  const [settings, setSettings] = useState<{ default_country: string; sync_typed: boolean } | null>(null);
  const [countries, setCountries] = useState<{ code: string; name: string }[]>([]);

  // What the server holds, so a failed save never shows an older choice.
  const load = useCallback(() => {
    getCurrentUser()
      .then((user) => {
        const names = new Intl.DisplayNames([i18n.language], { type: 'region' });
        setCountries(
          (user.phone_countries ?? [])
            .map((code) => ({ code, name: names.of(code) ?? code }))
            .sort((a, b) => a.name.localeCompare(b.name, i18n.language))
        );
        setSettings({ default_country: user.default_country ?? '', sync_typed: user.phone_sync_typed ?? false });
      })
      .catch((err) => showError(getErrorMessage(err)));
  }, [showError, i18n.language]);

  useEffect(load, [load]);

  const save = async (next: NonNullable<typeof settings>) => {
    setSettings(next);
    try {
      await updatePhoneSettings(next);
    } catch (err) {
      showError(getErrorMessage(err));
      load();
    }
  };

  if (!settings) return null;
  return (
    <Stack spacing={2}>
      <TextField
        select
        size="small"
        label={t('settings.phones.defaultCountry')}
        helperText={t('settings.phones.defaultCountryHint')}
        value={settings.default_country || NONE}
        onChange={(e) => save({ ...settings, default_country: e.target.value === NONE ? '' : e.target.value })}
      >
        <MenuItem value={NONE}>{t('settings.phones.none')}</MenuItem>
        {countries.map(({ code, name }) => <MenuItem key={code} value={code}>{name}</MenuItem>)}
      </TextField>
      <TextField
        select
        size="small"
        label={t('settings.phones.sync')}
        helperText={t('settings.phones.syncHint')}
        value={settings.sync_typed ? 'typed' : 'normalized'}
        onChange={(e) => save({ ...settings, sync_typed: e.target.value === 'typed' })}
      >
        <MenuItem value="normalized">{t('settings.phones.normalized')}</MenuItem>
        <MenuItem value="typed">{t('settings.phones.typed')}</MenuItem>
      </TextField>
    </Stack>
  );
}
