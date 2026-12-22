import { useState, useEffect, ReactElement, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Box,
  Card,
  CardContent,
  Typography,
  Divider,
  Stack,
  Alert,
  Button,
  Radio,
  RadioGroup,
  FormControlLabel,
  Autocomplete,
  TextField,
  Chip,
  CircularProgress,
} from '@mui/material';
import { CircleFilterMode, CircleFilterName, getCircleFilter, updateCircleFilter } from '../api/users';
import { getCircles } from '../api/contacts';

// One of the user's circle filters: all contacts, only some circles, or all but some.
// Its copy lives under settings.<filter>CircleFilter. Children are further settings of
// the same thing, shown below the filter.
export default function CircleFilterSettings({ filter, icon, children }: {
  filter: CircleFilterName;
  icon: ReactElement;
  children?: ReactNode;
}) {
  const { t: translate } = useTranslation();
  const t = (key: string, options: Record<string, unknown> = {}) =>
    translate(`settings.${filter}CircleFilter.${key}`, options);
  const [mode, setMode] = useState<CircleFilterMode>('all');
  const [circles, setCircles] = useState<string[]>([]);
  const [availableCircles, setAvailableCircles] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  // Without the stored filter the form would show a default that saving would
  // write over the real setting, so it stays hidden until the filter loads.
  const [filterLoaded, setFilterLoaded] = useState(false);
  const [circlesLoaded, setCirclesLoaded] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [success, setSuccess] = useState('');

  useEffect(() => {
    const load = async () => {
      setLoading(true);
      const [filterResult, circlesResult] = await Promise.allSettled([getCircleFilter(filter), getCircles()]);
      if (filterResult.status === 'fulfilled') {
        setMode(filterResult.value.mode);
        setCircles(filterResult.value.circles);
        setFilterLoaded(true);
      } else {
        const err = filterResult.reason;
        setError(err instanceof Error ? err.message : translate(`settings.${filter}CircleFilter.loadError`));
      }
      // Without the circle list the stored circles still show and can be removed.
      if (circlesResult.status === 'fulfilled') {
        setAvailableCircles(circlesResult.value);
        setCirclesLoaded(true);
      }
      setLoading(false);
    };
    load();
  }, [filter, translate]);

  const handleSave = async () => {
    try {
      setSaving(true);
      setError('');
      setSuccess('');
      const saved = await updateCircleFilter(filter, { mode, circles: mode === 'all' ? [] : circles });
      setMode(saved.mode);
      setCircles(saved.circles);
      setSuccess(t('saveSuccess'));
    } catch (err) {
      setError(err instanceof Error ? err.message : t('saveError'));
    } finally {
      setSaving(false);
    }
  };

  const needsCircles = mode !== 'all' && circles.length === 0;
  const isInUse = (circle: string) =>
    availableCircles.some((c) => c.toLowerCase() === circle.toLowerCase());
  // Circles no contact belongs to any more. An include filter made only of
  // these would let no contact through.
  const unusedCircles = circlesLoaded ? circles.filter((c) => !isInUse(c)) : [];
  const options = [...availableCircles, ...circles.filter((c) => !isInUse(c))];

  return (
    <Card sx={{ mb: 2 }}>
      <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
        <Box sx={{ display: 'flex', alignItems: 'center', mb: 1 }}>
          <Box sx={{ mr: 1, display: 'flex', color: 'text.secondary', fontSize: 20 }}>{icon}</Box>
          <Typography variant="subtitle1" sx={{ fontWeight: 500 }}>
            {t('title')}
          </Typography>
        </Box>
        <Divider sx={{ mb: 1.5 }} />

        <Stack spacing={1.5}>
          <Typography variant="body2" sx={{
            color: "text.secondary"
          }}>
            {t('description')}
          </Typography>
          {filter === 'carddav' && (
            <Typography variant="body2" sx={{
              color: "text.secondary"
            }}>
              {t('signInHint')}
            </Typography>
          )}

          {error && <Alert severity="error" sx={{ py: 0 }}>{error}</Alert>}
          {success && <Alert severity="success" sx={{ py: 0 }}>{success}</Alert>}

          {loading ? (
            <Typography variant="body2" sx={{
              color: "text.secondary"
            }}>
              {t('loading')}
            </Typography>
          ) : !filterLoaded ? null : (
            <>
              <RadioGroup
                value={mode}
                onChange={(e) => {
                  setMode(e.target.value as CircleFilterMode);
                  setSuccess('');
                }}
              >
                <FormControlLabel value="all" control={<Radio size="small" />} label={t('modeAll')} />
                <FormControlLabel value="include" control={<Radio size="small" />} label={t('modeInclude')} />
                <FormControlLabel value="exclude" control={<Radio size="small" />} label={t('modeExclude')} />
              </RadioGroup>

              {mode !== 'all' && (
                <Autocomplete
                  multiple
                  size="small"
                  options={options}
                  value={circles}
                  onChange={(_, value) => {
                    setCircles(value);
                    setSuccess('');
                  }}
                  renderValue={(value, getItemProps) =>
                    value.map((option, index) => {
                      const { key, ...tagProps } = getItemProps({ index });
                      return (
                        <Chip
                          key={key}
                          label={option}
                          size="small"
                          color={unusedCircles.includes(option) ? 'warning' : 'default'}
                          {...tagProps}
                        />
                      );
                    })
                  }
                  renderInput={(params) => (
                    <TextField
                      {...params}
                      label={t('circlesLabel')}
                      error={needsCircles}
                      helperText={needsCircles ? t('circlesRequired') : undefined}
                    />
                  )}
                  noOptionsText={t('noCircles')}
                />
              )}

              {mode !== 'all' && unusedCircles.length > 0 && (
                <Alert severity="warning" sx={{ py: 0 }}>
                  {mode === 'include' && unusedCircles.length === circles.length
                    ? t('allCirclesUnused')
                    : t('unusedCircles', { circles: unusedCircles.join(', ') })}
                </Alert>
              )}
              {filter === 'carddav' && mode === 'include' && (
                <Alert severity="info" sx={{ py: 0 }}>
                  {t('includeNewContactsHint')}
                </Alert>
              )}
              {filter === 'carddav' && mode !== 'all' && (
                <Typography variant="body2" sx={{
                  color: "text.secondary"
                }}>
                  {t('removalHint')}
                </Typography>
              )}

              <Box>
                <Button
                  variant="contained"
                  size="small"
                  onClick={handleSave}
                  disabled={saving || needsCircles}
                  startIcon={saving ? <CircularProgress size={16} color="inherit" /> : undefined}
                >
                  {t('save')}
                </Button>
              </Box>
            </>
          )}
          {children && <Divider />}
          {children}
        </Stack>
      </CardContent>
    </Card>
  );
}
