import { useCallback, useEffect, useState } from 'react';
import { Alert, Box, Button, ButtonBase, IconButton, LinearProgress, Typography } from '@mui/material';
import AddPhotoAlternateIcon from '@mui/icons-material/AddPhotoAlternate';
import AccountCircleIcon from '@mui/icons-material/AccountCircle';
import AccountCircleOutlinedIcon from '@mui/icons-material/AccountCircleOutlined';
import PhotoLibraryIcon from '@mui/icons-material/PhotoLibrary';
import { useTranslation } from 'react-i18next';
import {
  ContactImages,
  deleteImage,
  getContactImages,
  imageUrl,
  MAX_CONTACT_IMAGES,
  saveImages,
  setProfileImage,
  StagedImage,
} from '../api/images';
import { ApiError } from '../api/client';
import { isDemoMode } from '../auth';
import { useDateFormat } from '../DateFormatProvider';
import { useImageFiles } from '../hooks/useImageFiles';
import { useImmichConnection } from '../hooks/useImmichConnection';
import { useConfirm } from './ConfirmDialog';
import ImageGrid from './ImageGrid';
import ImageLightbox from './ImageLightbox';
import ImmichPhotoDialog from './ImmichPhotoDialog';
import ProfilePictureUploadDialog from './ProfilePictureUploadDialog';

interface ContactPhotosProps {
  contactId: number;
  /** The contact's profile picture: its file name, and the picture to show. */
  photo: string;
  photoSrc: string;
  onPhotoChange: (photo: string) => void | Promise<void>;
}

const move = <T,>(list: T[], from: number, to: number) => {
  const next = [...list];
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
};

/** The photo gallery of a contact, and the images of its notes and activities. Changes are saved at once. */
export default function ContactPhotos({ contactId, photo, photoSrc, onPhotoChange }: ContactPhotosProps) {
  const { t } = useTranslation();
  const { formatDate } = useDateFormat();
  const { confirm, confirmDialog } = useConfirm();
  const { data: immich } = useImmichConnection();
  const [images, setImages] = useState<ContactImages | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [immichOpen, setImmichOpen] = useState(false);
  const [viewed, setViewed] = useState<{ list: 'own' | 'shared' | 'profile'; index: number } | null>(null);
  const [cropping, setCropping] = useState<number | null>(null);
  const [failed, setFailed] = useState<number[]>([]);
  const demo = isDemoMode();

  const showFailure = useCallback(
    (err: unknown, fallback: string) => setError(err instanceof ApiError ? err.getDisplayMessage() : fallback),
    []
  );

  // Loaded again when the profile picture changes: it may have come from, or joined, the images.
  useEffect(() => {
    let current = true;
    getContactImages(contactId).then(
      (loaded) => current && setImages(loaded),
      (err) => current && showFailure(err, t('contactPhotos.loadError'))
    );
    return () => {
      current = false;
    };
  }, [contactId, photo, showFailure, t]);

  const own = images?.image_ids ?? [];
  const shared = images?.shared ?? [];
  const room = MAX_CONTACT_IMAGES - own.length;

  // Runs a change and then shows what the server has, also when only a part of it worked.
  // Tells whether all of it did.
  const change = async (work: () => Promise<void>, failure = t('contactPhotos.saveError')) => {
    setSaving(true);
    setError('');
    let ok = true;
    try {
      await work();
    } catch (err) {
      ok = false;
      showFailure(err, failure);
    }
    try {
      setImages(await getContactImages(contactId));
    } catch (err) {
      ok = false;
      showFailure(err, t('contactPhotos.loadError'));
    } finally {
      setSaving(false);
    }
    return ok;
  };

  const store = (next: StagedImage[]) => saveImages('contacts', contactId, next, own);

  const add = (files: File[]) => {
    const fitting = files.slice(0, Math.max(0, room));
    void change(async () => {
      if (fitting.length > 0) await store([...own, ...fitting]);
    }).then((ok) => {
      // A photo that was not saved is the more important news.
      if (ok && fitting.length < files.length) setError(t('itemImage.limit', { max: MAX_CONTACT_IMAGES }));
    });
  };
  const { dragging, dropProps } = useImageFiles(add, !demo && images !== null && !saving);

  const reorder = (from: number, to: number) => {
    const next = move(own, from, to);
    // Shown at once; an arrow that answers late feels broken.
    setImages((prev) => prev && { ...prev, image_ids: next });
    void change(() => store(next));
  };

  const remove = async (id: number) => {
    const isProfile = id === images?.profile_image_id;
    const confirmed = await confirm({
      message: isProfile ? t('contactPhotos.confirmDeleteProfile') : t('contactPhotos.confirmDelete'),
      confirmLabel: t('common.delete'),
      destructive: true,
    });
    if (!confirmed) return;
    await change(async () => {
      await deleteImage(id);
      if (isProfile) await onPhotoChange('');
    });
  };

  const list =
    viewed?.list === 'own'
      ? { srcs: own.map((id) => imageUrl(id)), captions: undefined }
      : viewed?.list === 'shared'
        ? {
            srcs: shared.map((image) => imageUrl(image.image_id)),
            captions: shared.map((image) => `${image.title} · ${formatDate(image.date)}`),
          }
        : { srcs: [photoSrc], captions: undefined };

  const profileFromElsewhere = !!photoSrc && images !== null && images.profile_image_id === null;
  const empty = images !== null && own.length === 0 && shared.length === 0 && !profileFromElsewhere;

  return (
    <Box
      {...dropProps}
      sx={{ outline: dragging ? '2px dashed' : 'none', outlineColor: 'primary.main', outlineOffset: 4, borderRadius: 1, minHeight: 160 }}
    >
      {!demo && (
        <Box sx={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'flex-end', gap: 0.5, mb: 1.5 }}>
          <Button component="label" variant="outlined" size="small" startIcon={<AddPhotoAlternateIcon />} disabled={!images || saving || room <= 0}>
            {t('contactPhotos.add')}
            <input
              hidden
              multiple
              type="file"
              accept="image/*,.heic,.heif"
              disabled={!images || saving || room <= 0}
              onChange={(e) => {
                const files = Array.from(e.target.files ?? []);
                e.target.value = '';
                if (files.length > 0) add(files);
              }}
            />
          </Button>
          {immich?.connected && (
            <Button
              variant="outlined"
              size="small"
              startIcon={<PhotoLibraryIcon />}
              disabled={!images || saving || room <= 0}
              onClick={() => setImmichOpen(true)}
            >
              {t('immich.photos.pick')}
            </Button>
          )}
        </Box>
      )}
      {/* Takes its room always, so the photos do not jump. */}
      <Box sx={{ height: 4, mb: 1 }}>{(saving || (!images && !error)) && <LinearProgress aria-label={t('common.loading')} />}</Box>
      {error && (
        <Alert severity="error" onClose={() => setError('')} sx={{ mb: 2 }}>
          {error}
        </Alert>
      )}
      {empty && (
        <Typography color="text.secondary" sx={{ textAlign: 'center', py: 3 }}>
          {demo ? t('contactPhotos.none') : t('contactPhotos.empty')}
        </Typography>
      )}

      {profileFromElsewhere && (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, mb: 2 }}>
          <ButtonBase
            aria-label={t('contactPhotos.current')}
            onClick={() => setViewed({ list: 'profile', index: 0 })}
            sx={{ borderRadius: '50%', overflow: 'hidden', cursor: 'zoom-in', flexShrink: 0 }}
          >
            <Box component="img" src={photoSrc} alt="" sx={{ display: 'block', width: 64, height: 64, objectFit: 'cover' }} />
          </ButtonBase>
          <Box>
            <Typography variant="body2">{t('contactPhotos.current')}</Typography>
            <Typography variant="caption" color="text.secondary">
              {t('contactPhotos.currentHint')}
            </Typography>
          </Box>
        </Box>
      )}

      {own.length > 0 &&
        (demo ? (
          <Tiles
            images={own.map((id, i) => ({ id, label: t('itemImage.altNumber', { number: i + 1 }) }))}
            onView={(index) => setViewed({ list: 'own', index })}
          />
        ) : (
          <ImageGrid
            label={t('contactPhotos.tab')}
            disabled={saving}
            images={own.map((id) => ({
              key: id,
              src: imageUrl(id, 'thumbnail'),
              placeholder: failed.includes(id) ? t('contactPhotos.missing') : undefined,
            }))}
            onView={(index) => setViewed({ list: 'own', index })}
            onRemove={(index) => remove(own[index])}
            onMove={reorder}
            onLoadError={(index) => setFailed((prev) => [...prev, own[index]])}
            middle={(index) => {
              const isProfile = own[index] === images?.profile_image_id;
              const name = isProfile ? t('contactPhotos.isProfile') : t('contactPhotos.useAsProfile');
              return (
                <IconButton
                  size="small"
                  color={isProfile ? 'primary' : 'default'}
                  disabled={saving || failed.includes(own[index])}
                  aria-label={`${name} (${index + 1})`}
                  aria-pressed={isProfile}
                  title={name}
                  onClick={() => setCropping(own[index])}
                >
                  {isProfile ? <AccountCircleIcon fontSize="small" /> : <AccountCircleOutlinedIcon fontSize="small" />}
                </IconButton>
              );
            }}
          />
        ))}

      {shared.length > 0 && (
        <>
          <Typography variant="subtitle2" color="text.secondary" sx={{ mt: 2, mb: 1 }}>
            {t('contactPhotos.shared')}
          </Typography>
          <Tiles
            images={shared.map((image) => ({ id: image.image_id, label: `${image.title} · ${formatDate(image.date)}` }))}
            onView={(index) => setViewed({ list: 'shared', index })}
          />
        </>
      )}

      <ImageLightbox
        srcs={list.srcs}
        captions={list.captions}
        index={viewed?.index ?? null}
        onChange={(index) => setViewed((prev) => (prev && index !== null ? { ...prev, index } : null))}
      />
      <ProfilePictureUploadDialog
        open={cropping !== null}
        source={cropping === null ? undefined : imageUrl(cropping)}
        onClose={() => setCropping(null)}
        onUpload={async ({ crop }) => {
          if (cropping === null) return;
          const contact = await setProfileImage(contactId, cropping, crop);
          await onPhotoChange(contact.photo);
        }}
      />
      {immich?.connected && (
        <ImmichPhotoDialog open={immichOpen} onClose={() => setImmichOpen(false)} onPick={add} max={room} contactId={contactId} />
      )}
      {confirmDialog}
    </Box>
  );
}

/** Images to view only, each with a name that also shows on hover. */
function Tiles({ images, onView }: { images: { id: number; label: string }[]; onView: (index: number) => void }) {
  return (
    <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
      {images.map(({ id, label }, index) => (
        <ButtonBase
          key={id}
          aria-label={label}
          title={label}
          onClick={() => onView(index)}
          sx={{ width: 112, height: 112, borderRadius: 1, overflow: 'hidden', bgcolor: 'action.hover', cursor: 'zoom-in' }}
        >
          <Box component="img" src={imageUrl(id, 'thumbnail')} alt="" loading="lazy" sx={{ width: '100%', height: '100%', objectFit: 'cover' }} />
        </ButtonBase>
      ))}
    </Box>
  );
}
