import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Avatar,
  Button,
  CircularProgress,
  DialogActions,
  DialogContent,
  DialogTitle,
  List,
  ListItemAvatar,
  ListItemButton,
  ListItemText,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import AppDialog from './AppDialog';
import {
  getImmichPeople,
  immichThumbnailUrl,
  ImmichPerson,
  linkImmichPerson,
  unlinkImmichPerson,
} from '../api/immich';
import { getErrorMessage } from '../utils/errorHandler';

type LinkedContact = Awaited<ReturnType<typeof linkImmichPerson>>;

interface ImmichPersonDialogProps {
  open: boolean;
  onClose: () => void;
  contactId: number;
  /** The Immich person the contact is linked to, empty when there is none. */
  personId: string;
  /** Where a browser reaches the Immich server. */
  webUrl: string;
  /** Called with the contact as the server returned it after a link, a new photo or an unlink. */
  onChanged: (contact: LinkedContact) => void;
}

// Links a contact to a person on the user's Immich server, and for a linked contact
// opens the person in Immich, takes over the person's picture or removes the link.
export default function ImmichPersonDialog({ open, onClose, contactId, personId, webUrl, onChanged }: ImmichPersonDialogProps) {
  const { t } = useTranslation();
  const [people, setPeople] = useState<ImmichPerson[] | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [search, setSearch] = useState('');

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    setPeople(null);
    setError('');
    setSearch('');
    getImmichPeople()
      .then((loaded) => !cancelled && setPeople(loaded))
      .catch((err) => !cancelled && setError(getErrorMessage(err)));
    return () => {
      cancelled = true;
    };
  }, [open]);

  const run = async (action: () => Promise<LinkedContact>) => {
    setBusy(true);
    setError('');
    try {
      onChanged(await action());
      onClose();
    } catch (err) {
      setError(getErrorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const linked = people?.find((p) => p.id === personId);
  const matches = (people ?? []).filter((p) => p.name.toLowerCase().includes(search.trim().toLowerCase()));

  return (
    <AppDialog open={open} onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>{t('immich.person.title')}</DialogTitle>
      <DialogContent>
        {error && (
          <Alert severity="error" sx={{ mb: 1.5 }}>
            {error}
          </Alert>
        )}
        {!people && !error && <CircularProgress size={24} />}
        {/* Also without the people: removing a link needs nothing from Immich. */}
        {personId && (people || error) && (
          <Stack spacing={1.5} sx={{ alignItems: 'flex-start' }}>
            <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
              <Avatar src={immichThumbnailUrl(personId)} sx={{ width: 64, height: 64 }} />
              <Typography>{linked?.name || (people && t('immich.person.missing'))}</Typography>
            </Stack>
            <Button
              size="small"
              startIcon={<OpenInNewIcon />}
              href={`${webUrl}/people/${personId}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              {t('immich.person.open')}
            </Button>
            <Button size="small" disabled={busy || !linked} onClick={() => run(() => linkImmichPerson(contactId, personId, true))}>
              {t('immich.person.usePhoto')}
            </Button>
            <Button size="small" color="error" disabled={busy} onClick={() => run(() => unlinkImmichPerson(contactId))}>
              {t('immich.person.unlink')}
            </Button>
          </Stack>
        )}
        {people && !personId && (
          <>
            <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
              {t('immich.person.choose')}
            </Typography>
            <TextField
              label={t('immich.person.search')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              size="small"
              fullWidth
              autoFocus
            />
            <List dense sx={{ maxHeight: 320, overflowY: 'auto' }}>
              {matches.map((person) => (
                <ListItemButton
                  key={person.id}
                  disabled={busy || person.contact_id !== 0}
                  onClick={() => run(() => linkImmichPerson(contactId, person.id))}
                >
                  <ListItemAvatar>
                    <Avatar src={immichThumbnailUrl(person.id)} slotProps={{ img: { loading: 'lazy' } }} />
                  </ListItemAvatar>
                  <ListItemText
                    primary={person.name}
                    secondary={person.contact_id !== 0 ? t('immich.person.taken') : undefined}
                  />
                </ListItemButton>
              ))}
            </List>
            {matches.length === 0 && (
              <Typography variant="body2" color="text.secondary">
                {t('immich.person.none')}
              </Typography>
            )}
          </>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('common.close')}</Button>
      </DialogActions>
    </AppDialog>
  );
}
