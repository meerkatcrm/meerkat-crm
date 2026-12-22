import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FormControlLabel, Switch, Typography } from '@mui/material';
import { getCurrentUser } from '../api/admin';
import { updateCardDavHideDeceased } from '../api/users';
import { useSnackbar } from '../context/SnackbarContext';
import { getErrorMessage } from '../utils/errorHandler';

// The switch that keeps deceased contacts out of the address book the built-in
// CardDAV server shows the user's devices. It saves at once.
export default function CardDavDeceasedSetting() {
  const { t } = useTranslation();
  const { showError } = useSnackbar();
  // null until the setting is loaded: the switch must not show "off" for one that is on.
  const [hide, setHide] = useState<boolean | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    getCurrentUser()
      .then((user) => setHide(user.carddav_hide_deceased ?? false))
      .catch((err) => showError(getErrorMessage(err)));
  }, [showError]);

  const handleToggle = async (next: boolean) => {
    setSaving(true);
    try {
      setHide(await updateCardDavHideDeceased(next));
    } catch (err) {
      showError(getErrorMessage(err));
    } finally {
      setSaving(false);
    }
  };

  if (hide === null) return null;
  return (
    <>
      <FormControlLabel
        control={<Switch size="small" checked={hide} disabled={saving} onChange={(e) => handleToggle(e.target.checked)} />}
        label={t('settings.carddavCircleFilter.hideDeceased')}
      />
      <Typography variant="body2" sx={{ color: 'text.secondary' }}>
        {t('settings.carddavCircleFilter.hideDeceasedHint')}
      </Typography>
    </>
  );
}
