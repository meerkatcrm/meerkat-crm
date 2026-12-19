import { Autocomplete, TextField, createFilterOptions } from '@mui/material';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

// Stored as these keys and shown translated; any other stored value is the user's own wording.
const GENDER_KEYS = ['male', 'female', 'other', 'prefer_not_to_say'];

export function genderLabel(t: TFunction, value: string): string {
  return GENDER_KEYS.includes(value) ? t(`contacts.${value}`) : value;
}

const filterByText = createFilterOptions<string>();

interface GenderFieldProps {
  label: string;
  value: string;
  onChange: (value: string) => void;
  size?: 'small' | 'medium';
}

/** Gender input: suggests the built-in genders and accepts free text. */
export default function GenderField({ label, value, onChange, size }: GenderFieldProps) {
  const { t } = useTranslation();
  const labels = GENDER_KEYS.map((key) => t(`contacts.${key}`));
  // A typed or picked label of a built-in gender is stored as its key, so it follows the language.
  const toStored = (text: string) =>
    GENDER_KEYS[labels.findIndex((option) => option.toLowerCase() === text.trim().toLowerCase())] ?? text;

  return (
    <Autocomplete
      freeSolo
      fullWidth
      size={size}
      options={labels}
      // A stored built-in gender still offers the others; own wording narrows the list away.
      filterOptions={(options, state) => (options.includes(state.inputValue) ? options : filterByText(options, state))}
      inputValue={genderLabel(t, value)}
      onInputChange={(_, text) => onChange(toStored(text))}
      renderInput={(params) => (
        <TextField
          {...params}
          label={label}
          slotProps={{ ...params.slotProps, htmlInput: { ...params.slotProps.htmlInput, maxLength: 50 } }}
        />
      )}
    />
  );
}
