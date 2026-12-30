import { useCallback, useEffect, useState } from 'react';
import { Link as RouterLink, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Autocomplete,
  Box,
  Button,
  Card,
  CardActions,
  CardContent,
  CircularProgress,
  Link,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import ArrowBackIcon from '@mui/icons-material/ArrowBack';
import { acceptPhoneReview, getPhoneReviews, PhoneReview, rejectPhoneReview } from './api/phoneReviews';
import { ApiError } from './api/client';
import { useSnackbar } from './context/SnackbarContext';
import { getErrorMessage } from './utils/errorHandler';
import { contactDisplayName } from './utils/contactName';

const keyOf = (item: PhoneReview) => JSON.stringify([item.contact_id, item.type, item.value, item.proposed]);

// What the server compares with its own data before it writes anything.
const decisionOf = ({ contact_id, value, type, proposed }: PhoneReview) => ({ contact_id, value, type, proposed });
const acceptance = (item: PhoneReview, new_type: string, keep_both: boolean) => ({
  ...decisionOf(item),
  duplicate_labels: item.duplicate_labels,
  new_type,
  keep_both,
});

// The data changed since it was listed, or the number is no longer under review.
const isStale = (err: unknown) => err instanceof ApiError && (err.status === 404 || err.status === 409);

export default function PhoneReviewPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { showError, showInfo } = useSnackbar();
  const [items, setItems] = useState<PhoneReview[] | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  // Edited labels, held here so that Accept all sends them too.
  const [labels, setLabels] = useState<Record<string, string>>({});
  const labelOf = (item: PhoneReview) => labels[keyOf(item)] ?? item.proposed_type;

  const load = useCallback(async () => {
    try {
      setItems(await getPhoneReviews());
      setError('');
    } catch (err) {
      // Cards read before a write may no longer be true.
      setItems(null);
      setError(getErrorMessage(err));
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  // One write at a time, and the list is read again whatever its outcome.
  const run = async (write: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await write();
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 404)) {
        showError(isStale(err) ? t('phoneReview.changed') : getErrorMessage(err));
      }
    }
    await load();
    setBusy(false);
  };

  // Leaves out what would remove an entry labelled unlike its card's field: that needs a look.
  const acceptAll = async () => {
    let skipped = 0;
    for (const item of items ?? []) {
      if (item.duplicate_labels.some((l) => l !== labelOf(item))) {
        skipped++;
        continue;
      }
      try {
        await acceptPhoneReview(acceptance(item, labelOf(item), false));
      } catch (err) {
        // An earlier accept can settle or change a later item.
        if (!isStale(err)) throw err;
        // 404: already settled, so nothing is left to look at.
        if ((err as ApiError).status === 409) skipped++;
      }
    }
    if (skipped) showInfo(t('phoneReview.acceptAllSkipped', { count: skipped }));
  };

  // Identical entries are told apart by their order.
  const seen: Record<string, number> = {};
  const cardKey = (item: PhoneReview) => {
    const key = keyOf(item);
    seen[key] = (seen[key] ?? 0) + 1;
    return `${key}#${seen[key]}`;
  };

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Button startIcon={<ArrowBackIcon />} onClick={() => navigate('/contacts')} sx={{ mb: 1 }}>
        {t('contacts.title')}
      </Button>
      <Stack direction="row" spacing={2} sx={{ justifyContent: 'space-between', alignItems: 'center', mb: 2 }}>
        <Typography variant="h5">{t('phoneReview.title')}</Typography>
        {!!items?.length && (
          <Button variant="outlined" disabled={busy} onClick={() => run(acceptAll)}>
            {t('phoneReview.acceptAll')}
          </Button>
        )}
      </Stack>

      {error && <Alert severity="error" sx={{ mb: 2 }}>{error}</Alert>}

      {!items ? (
        !error && (
          <Box sx={{ display: 'flex', justifyContent: 'center', mt: 4 }}>
            <CircularProgress />
          </Box>
        )
      ) : items.length === 0 ? (
        !error && <Alert severity="success">{t('phoneReview.empty')}</Alert>
      ) : (
        <Stack spacing={1.5}>
          {items.map((item, index) => {
            const label = labelOf(item);
            const setLabel = (value: string) => setLabels((old) => ({ ...old, [keyOf(item)]: value }));
            const duplicates = item.duplicate_labels;
            const nameId = `phone-review-${index}`;
            return (
              <Card key={cardKey(item)} variant="outlined" role="group" aria-labelledby={nameId}>
                <CardContent sx={{ pb: 1 }}>
                  <Link id={nameId} component={RouterLink} to={`/contacts/${item.contact_id}`} underline="hover">
                    {contactDisplayName(item)}
                  </Link>
                  <Typography sx={{ my: 1, overflowWrap: 'anywhere' }}>
                    {item.typed || item.value} → {item.proposed}
                  </Typography>
                  <Autocomplete
                    freeSolo
                    disabled={busy}
                    size="small"
                    sx={{ maxWidth: 320 }}
                    options={[...new Set([item.proposed_type, ...duplicates])].filter(Boolean)}
                    value={label}
                    inputValue={label}
                    onChange={(_, value) => setLabel(value ?? '')}
                    onInputChange={(_, value) => setLabel(value)}
                    renderInput={(params) => (
                      <TextField
                        {...params}
                        label={t('phoneReview.label')}
                        slotProps={{ ...params.slotProps, htmlInput: { ...params.slotProps.htmlInput, maxLength: 30 } }}
                      />
                    )}
                  />
                  {duplicates.length > 0 && (
                    <Typography variant="body2" sx={{ mt: 1, color: 'text.secondary' }}>
                      {t('phoneReview.duplicate', {
                        labels: duplicates.map((l) => l || t('phoneReview.noLabel')).join(', '),
                      })}
                    </Typography>
                  )}
                </CardContent>
                <CardActions sx={{ justifyContent: 'flex-end', flexWrap: 'wrap' }}>
                  {item.proposed !== item.value && (
                    <Button size="small" disabled={busy} onClick={() => run(() => rejectPhoneReview(decisionOf(item)))}>
                      {t('phoneReview.keepTyped')}
                    </Button>
                  )}
                  {duplicates.length > 0 && (
                    <Button size="small" disabled={busy} onClick={() => run(() => acceptPhoneReview(acceptance(item, label, true)))}>
                      {t('phoneReview.keepBoth')}
                    </Button>
                  )}
                  <Button size="small" variant="contained" disabled={busy} onClick={() => run(() => acceptPhoneReview(acceptance(item, label, false)))}>
                    {t('phoneReview.accept')}
                  </Button>
                </CardActions>
              </Card>
            );
          })}
        </Stack>
      )}
    </Box>
  );
}
