import { useEffect, useState } from 'react';
import { Autocomplete, Box, Chip, CircularProgress, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Activity, getActivities } from '../api/activities';
import { useDateFormat } from '../DateFormatProvider';
import { useDebouncedValue } from '../hooks/useDebounce';
import { contactDisplayName } from '../utils/contactName';
import { handleFetchError } from '../utils/errorHandler';

// The latest activities; older ones are reached by typing.
const SEARCH_LIMIT = 50;
const SEARCH_DEBOUNCE_MS = 300;

interface ExistingActivitiesPickerProps {
  /** Activities this contact is in already are shown, but cannot be chosen. */
  contactId: number;
  value: Activity[];
  onChange: (activities: Activity[]) => void;
  initialSearch?: string;
  error?: string;
}

export default function ExistingActivitiesPicker({
  contactId,
  value,
  onChange,
  initialSearch = '',
  error,
}: ExistingActivitiesPickerProps) {
  const { t } = useTranslation();
  const { formatDateRange } = useDateFormat();
  const [search, setSearch] = useState(initialSearch.trim());
  const debouncedSearch = useDebouncedValue(search, SEARCH_DEBOUNCE_MS);
  const [options, setOptions] = useState<Activity[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadFailed, setLoadFailed] = useState(false);

  useEffect(() => {
    // A slower response for an earlier query must not replace a newer one.
    let cancelled = false;
    setLoading(true);
    getActivities({ limit: SEARCH_LIMIT, includeContacts: true, search: debouncedSearch })
      .then((response) => {
        if (cancelled) return;
        setOptions(response.activities);
        setLoadFailed(false);
      })
      .catch((err) => {
        if (cancelled) return;
        handleFetchError(err, 'loading activities');
        setOptions([]);
        setLoadFailed(true);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [debouncedSearch]);

  const dates = (activity: Activity) => formatDateRange(activity.date, activity.end_date);
  const isParticipant = (activity: Activity) => (activity.contacts ?? []).some((c) => c.ID === contactId);

  return (
    <Autocomplete
      multiple
      openOnFocus
      options={options}
      getOptionLabel={(activity) => `${activity.title} (${dates(activity)})`}
      getOptionKey={(activity) => activity.ID}
      getOptionDisabled={isParticipant}
      isOptionEqualToValue={(option, selected) => option.ID === selected.ID}
      filterOptions={(x) => x}
      value={value}
      onChange={(_, next) => onChange(next)}
      inputValue={search}
      onInputChange={(_, input, reason) => {
        // 'reset' is the picker setting itself up; it would drop the initial search.
        if (reason !== 'reset') setSearch(input);
      }}
      loading={loading}
      loadingText={t('app.loading')}
      noOptionsText={loadFailed ? t('activityDialog.loadExistingError') : t('activities.noActivities')}
      renderOption={({ key, ...props }, activity) => {
        const others = (activity.contacts ?? []).filter((c) => c.ID !== contactId);
        return (
          <Box component="li" key={key} {...props}>
            <Box sx={{ minWidth: 0 }}>
              <Typography sx={{ overflowWrap: 'anywhere' }}>{activity.title}</Typography>
              <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
                {[dates(activity), activity.location, others.map((c) => contactDisplayName(c)).join(', ')]
                  .filter(Boolean)
                  .join(' · ')}
              </Typography>
              {isParticipant(activity) && (
                <Typography variant="body2" color="text.secondary">
                  {t('activityDialog.alreadyInActivity')}
                </Typography>
              )}
            </Box>
          </Box>
        );
      }}
      renderValue={(selected, getItemProps) =>
        selected.map((activity, index) => (
          <Chip label={`${activity.title} (${dates(activity)})`} {...getItemProps({ index })} key={activity.ID} />
        ))
      }
      renderInput={(params) => (
        <TextField
          {...params}
          autoFocus
          label={t('activityDialog.activities')}
          placeholder={value.length === 0 ? t('activities.search') : undefined}
          error={!!error}
          helperText={error || t('activityDialog.existingHint')}
          slotProps={{
            ...params.slotProps,
            input: {
              ...params.slotProps.input,
              endAdornment: (
                <>
                  {loading ? <CircularProgress color="inherit" size={20} /> : null}
                  {params.slotProps.input.endAdornment}
                </>
              ),
            },
          }}
        />
      )}
    />
  );
}
