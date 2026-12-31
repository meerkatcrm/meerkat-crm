import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Box,
  Button,
  ButtonBase,
  CircularProgress,
  DialogActions,
  DialogContent,
  DialogTitle,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
} from '@mui/material';
import CheckCircleIcon from '@mui/icons-material/CheckCircle';
import AppDialog from './AppDialog';
import { fetchImmichPhoto, getImmichPhotos, ImmichPhoto, ImmichPhotoQuery, immichPhotoUrl } from '../api/immich';
import { useDateFormat } from '../DateFormatProvider';
import { getErrorMessage } from '../utils/errorHandler';

type Filter = 'date' | 'contact' | 'latest';

interface ImmichPhotoDialogProps {
  open: boolean;
  onClose: () => void;
  /** Called with the chosen photos as files. */
  onPick: (files: File[]) => void;
  /** How many photos may be chosen. */
  max: number;
  /** The day of the note or activity (YYYY-MM-DD), and the last day of an activity that spans several. */
  from?: string;
  to?: string;
  /** The contact a note is about. */
  contactId?: number;
}

// A photo of the grid, or its file name when the picture cannot be loaded: a key
// that may list photos and not view them, or a photo deleted meanwhile.
function Thumbnail({ photo }: { photo: ImmichPhoto }) {
  const [failed, setFailed] = useState(false);
  return failed ? (
    <Typography variant="caption" color="text.secondary" sx={{ p: 0.5, overflowWrap: 'anywhere' }}>
      {photo.file_name}
    </Typography>
  ) : (
    <Box
      component="img"
      src={immichPhotoUrl(photo.id)}
      alt={photo.file_name}
      loading="lazy"
      onError={() => setFailed(true)}
      sx={{ width: '100%', height: '100%', objectFit: 'cover' }}
    />
  );
}

// Picks photos from the user's Immich server: of the day of the note or activity,
// of the note's contact, or the latest.
export default function ImmichPhotoDialog({ open, onClose, onPick, max, from, to, contactId }: ImmichPhotoDialogProps) {
  const { t } = useTranslation();
  const { formatDate } = useDateFormat();
  const filters: Filter[] = [...(from ? ['date' as const] : []), ...(contactId ? ['contact' as const] : []), 'latest'];
  const [chosen, setChosen] = useState<Filter>('date');
  const filter = filters.includes(chosen) ? chosen : filters[0];
  const [photos, setPhotos] = useState<ImmichPhoto[]>([]);
  // Kept when the filter changes, so photos of several can be taken together.
  const [picked, setPicked] = useState<ImmichPhoto[]>([]);
  const [nextPage, setNextPage] = useState(0);
  const [unlinked, setUnlinked] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const query = useMemo<ImmichPhotoQuery>(
    () => (filter === 'date' ? { from, to } : filter === 'contact' ? { contactId } : {}),
    [filter, from, to, contactId]
  );

  // Loads a page of the photos. Only the answer to the latest request counts: an
  // older one belongs to another filter, or to the dialog before it was closed.
  const latest = useRef(0);
  const drop = useCallback(() => void latest.current++, []);
  const load = useCallback(
    async (page: number) => {
      const request = ++latest.current;
      setLoading(true);
      setError('');
      try {
        const result = await getImmichPhotos(query, page);
        if (request !== latest.current) return;
        setPhotos((prev) => (page === 1 ? result.photos : [...prev, ...result.photos]));
        setNextPage(result.next_page);
        setUnlinked(result.unlinked);
      } catch (err) {
        if (request === latest.current) setError(getErrorMessage(err));
      } finally {
        if (request === latest.current) setLoading(false);
      }
    },
    [query]
  );

  useEffect(() => {
    if (!open) return;
    setPhotos([]);
    setNextPage(0);
    setUnlinked(false);
    load(1);
    return drop;
  }, [open, load, drop]);

  useEffect(() => {
    if (open) setPicked([]);
  }, [open]);

  const toggle = (photo: ImmichPhoto) =>
    setPicked((prev) => (prev.some((p) => p.id === photo.id) ? prev.filter((p) => p.id !== photo.id) : [...prev, photo]));

  // Counted like a page: a photo that arrives after the dialog was closed or the
  // filter changed is not attached.
  const pick = async () => {
    const request = ++latest.current;
    setLoading(true);
    setError('');
    try {
      const files: File[] = [];
      for (const photo of picked) {
        files.push(await fetchImmichPhoto(photo));
        if (request !== latest.current) return;
      }
      onPick(files);
      onClose();
    } catch (err) {
      if (request === latest.current) setError(getErrorMessage(err));
    } finally {
      if (request === latest.current) setLoading(false);
    }
  };

  const filterLabel = (f: Filter) =>
    f === 'date'
      ? to && to !== from
        ? `${formatDate(from!)} – ${formatDate(to)}`
        : formatDate(from!)
      : t(`immich.photos.${f}`);

  return (
    <AppDialog open={open} onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>{t('immich.photos.title')}</DialogTitle>
      <DialogContent>
        {filters.length > 1 && (
          <ToggleButtonGroup
            exclusive
            size="small"
            value={filter}
            onChange={(_, value: Filter | null) => value && setChosen(value)}
            sx={{ mb: 2 }}
          >
            {filters.map((f) => (
              <ToggleButton key={f} value={f}>
                {filterLabel(f)}
              </ToggleButton>
            ))}
          </ToggleButtonGroup>
        )}
        {error && (
          <Alert severity="error" sx={{ mb: 1.5 }}>
            {error}
          </Alert>
        )}
        <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(120px, 1fr))', gap: 1 }}>
          {photos.map((photo) => {
            const chosen = picked.some((p) => p.id === photo.id);
            return (
              <ButtonBase
                key={photo.id}
                aria-pressed={chosen}
                disabled={loading || (!chosen && picked.length >= max)}
                onClick={() => toggle(photo)}
                title={photo.taken_on ? formatDate(photo.taken_on) : undefined}
                sx={{
                  position: 'relative',
                  aspectRatio: '1',
                  borderRadius: 1,
                  overflow: 'hidden',
                  bgcolor: 'action.hover',
                  outline: chosen ? '3px solid' : 'none',
                  outlineColor: 'primary.main',
                  '&.Mui-disabled': { opacity: 0.5 },
                }}
              >
                <Thumbnail photo={photo} />
                {chosen && (
                  <CheckCircleIcon
                    color="primary"
                    sx={{ position: 'absolute', top: 4, right: 4, bgcolor: 'common.white', borderRadius: '50%' }}
                  />
                )}
              </ButtonBase>
            );
          })}
        </Box>
        {loading && <CircularProgress size={24} sx={{ display: 'block', mt: 1.5 }} />}
        {!loading && !error && photos.length === 0 && nextPage === 0 && (
          <Typography variant="body2" color="text.secondary">
            {t(unlinked ? 'immich.photos.unlinked' : 'immich.photos.none')}
          </Typography>
        )}
        {!loading && nextPage > 0 && (
          <Button size="small" onClick={() => load(nextPage)} sx={{ mt: 1.5 }}>
            {t('immich.photos.more')}
          </Button>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="contained" onClick={pick} disabled={loading || picked.length === 0}>
          {t('immich.photos.add', { number: picked.length })}
        </Button>
      </DialogActions>
    </AppDialog>
  );
}
