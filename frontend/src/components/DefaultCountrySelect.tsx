import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FormControl, InputLabel, MenuItem, Select } from '@mui/material';
import { getDefaultCountry } from '../api/users';
import { countryName } from '../utils/phoneCountry';

// The select's own value for "none" (""), so that choosing it differs from no choice (null).
const NONE = 'none';

export default function DefaultCountrySelect({ value, onChange }: { value: string | null; onChange: (code: string) => void }) {
  const { t, i18n } = useTranslation();
  const [countries, setCountries] = useState<string[]>([]);

  useEffect(() => {
    getDefaultCountry().then((s) => setCountries(s?.countries ?? [])).catch(console.error);
  }, []);

  const options = countries
    .map((code) => ({ code, name: countryName(code, i18n.language) }))
    .sort((a, b) => a.name.localeCompare(b.name, i18n.language));

  return (
    <FormControl fullWidth size="small">
      <InputLabel id="country-select-label">{t('settings.defaultCountry.label')}</InputLabel>
      <Select
        labelId="country-select-label"
        label={t('settings.defaultCountry.label')}
        value={value === '' ? NONE : value && countries.includes(value) ? value : ''}
        onChange={(e) => onChange(e.target.value === NONE ? '' : e.target.value)}
      >
        <MenuItem value={NONE}>{t('settings.defaultCountry.none')}</MenuItem>
        {options.map(({ code, name }) => <MenuItem key={code} value={code}>{name}</MenuItem>)}
      </Select>
    </FormControl>
  );
}
