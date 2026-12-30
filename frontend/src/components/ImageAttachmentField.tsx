import { useEffect, useRef, useState } from 'react';
import { Box, Button, ButtonBase, IconButton, Typography } from '@mui/material';
import AddPhotoAlternateIcon from '@mui/icons-material/AddPhotoAlternate';
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft';
import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import CloseIcon from '@mui/icons-material/Close';
import PhotoLibraryIcon from '@mui/icons-material/PhotoLibrary';
import { useTranslation } from 'react-i18next';
import { imageUrl, MAX_ITEM_IMAGES, StagedImage } from '../api/images';
import { isDemoMode } from '../auth';
import ImageLightbox from './ImageLightbox';
import ItemImages from './ItemImages';
import ImmichPhotoDialog from './ImmichPhotoDialog';
import { useImageFiles } from '../hooks/useImageFiles';
import { useImmichConnection } from '../hooks/useImmichConnection';
import { useDateFormat } from '../DateFormatProvider';

const TILE = 112;

interface ImageAttachmentFieldProps {
  value: StagedImage[];
  onChange: (value: StagedImage[]) => void;
  /**
   * What the Immich photos on offer are narrowed to: the date of the note or
   * activity and the last day of an activity, as typed, and the contact of a note.
   */
  date?: string;
  endDate?: string;
  contactId?: number;
}

// An object URL for each file in images, revoked when it is no longer among them.
function useFileUrls(images: StagedImage[]): Map<File, string> {
  const urls = useRef(new Map<File, string>());
  const [shown, setShown] = useState(new Map<File, string>());
  useEffect(() => {
    let changed = false;
    for (const [file, url] of urls.current) {
      if (images.includes(file)) continue;
      URL.revokeObjectURL(url);
      urls.current.delete(file);
      changed = true;
    }
    for (const image of images) {
      if (!(image instanceof File) || urls.current.has(image)) continue;
      urls.current.set(image, URL.createObjectURL(image));
      changed = true;
    }
    if (changed) setShown(new Map(urls.current));
  }, [images]);
  useEffect(() => {
    const all = urls.current;
    return () => {
      all.forEach((url) => URL.revokeObjectURL(url));
      all.clear();
    };
  }, []);
  return shown;
}

/** Picks, orders and removes the images of a note or activity. Nothing is uploaded until the form saves. */
export default function ImageAttachmentField({ value, onChange, date, endDate, contactId }: ImageAttachmentFieldProps) {
  const { t } = useTranslation();
  const { parseDateInput } = useDateFormat();
  const { data: immich } = useImmichConnection();
  const [immichOpen, setImmichOpen] = useState(false);
  const [viewed, setViewed] = useState<number | null>(null);
  const [leftOut, setLeftOut] = useState(false);
  // Some formats the server accepts cannot be shown here (HEIC outside Safari), and the
  // file of a saved image can be missing.
  const [noPreview, setNoPreview] = useState<StagedImage[]>([]);
  const demo = isDemoMode();
  const urls = useFileUrls(value);
  const from = (date && parseDateInput(date)) || undefined;
  const to = (endDate && parseDateInput(endDate)) || undefined;
  const room = MAX_ITEM_IMAGES - value.length;

  const add = (files: File[]) => {
    setLeftOut(files.length > room);
    if (room > 0) onChange([...value, ...files.slice(0, room)]);
  };
  const { dragging, dropProps } = useImageFiles(add, !demo);

  // The server refuses image changes in demo mode: show the saved images, offer no controls.
  if (demo) return <ItemImages ids={value.filter((image) => typeof image === 'number')} />;

  const remove = (index: number) => {
    setLeftOut(false);
    onChange(value.filter((_, i) => i !== index));
  };
  const swap = (index: number, other: number) => {
    const next = [...value];
    [next[index], next[other]] = [next[other], next[index]];
    onChange(next);
  };
  const src = (image: StagedImage, size: 'thumbnail' | 'full') =>
    image instanceof File ? urls.get(image) : imageUrl(image, size);
  const viewable = value.filter((image) => !noPreview.includes(image) && src(image, 'full'));

  return (
    <Box
      {...dropProps}
      sx={{
        p: 1.5,
        border: '1px dashed',
        borderColor: dragging ? 'primary.main' : 'divider',
        borderRadius: 1,
        bgcolor: dragging ? 'action.hover' : undefined,
      }}
    >
      {value.length > 0 && (
        <Box component="ul" aria-label={t('itemImage.list')} sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, m: 0, mb: 1, p: 0, listStyle: 'none' }}>
          {value.map((image, index) => {
            const number = index + 1;
            const url = src(image, 'thumbnail');
            return (
              <Box
                component="li"
                key={image instanceof File ? (url ?? `${image.name}-${index}`) : image}
                sx={{ width: TILE, borderRadius: 1, overflow: 'hidden', border: 1, borderColor: 'divider' }}
              >
                <Box sx={{ position: 'relative', height: TILE, bgcolor: 'action.hover' }}>
                  {noPreview.includes(image) ? (
                    <Typography variant="caption" component="p" sx={{ p: 1, pr: 4, color: 'text.secondary', overflowWrap: 'anywhere' }}>
                      {image instanceof File ? t('itemImage.noPreview', { name: image.name }) : t('itemImage.loadError')}
                    </Typography>
                  ) : (
                    url && (
                      <ButtonBase
                        aria-label={t('itemImage.altNumber', { number })}
                        onClick={() => setViewed(viewable.indexOf(image))}
                        sx={{ width: '100%', height: '100%', cursor: 'zoom-in' }}
                      >
                        <Box
                          component="img"
                          src={url}
                          alt=""
                          onError={() => setNoPreview((prev) => [...prev, image])}
                          sx={{ width: '100%', height: '100%', objectFit: 'cover' }}
                        />
                      </ButtonBase>
                    )
                  )}
                  <IconButton
                    size="small"
                    aria-label={t('itemImage.removeNumber', { number })}
                    title={t('itemImage.remove')}
                    onClick={() => remove(index)}
                    sx={{
                      position: 'absolute',
                      top: 2,
                      right: 2,
                      color: 'common.white',
                      bgcolor: 'rgba(0, 0, 0, 0.55)',
                      '&:hover': { bgcolor: 'error.main' },
                    }}
                  >
                    <CloseIcon fontSize="small" />
                  </IconButton>
                </Box>
                {value.length > 1 && (
                  <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <IconButton
                      size="small"
                      disabled={index === 0}
                      aria-label={t('itemImage.moveEarlier', { number })}
                      onClick={() => swap(index, index - 1)}
                    >
                      <ChevronLeftIcon fontSize="small" />
                    </IconButton>
                    <Typography variant="caption" color="text.secondary">
                      {number}
                    </Typography>
                    <IconButton
                      size="small"
                      disabled={index === value.length - 1}
                      aria-label={t('itemImage.moveLater', { number })}
                      onClick={() => swap(index, index + 1)}
                    >
                      <ChevronRightIcon fontSize="small" />
                    </IconButton>
                  </Box>
                )}
              </Box>
            );
          })}
        </Box>
      )}
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
        <Button component="label" size="small" startIcon={<AddPhotoAlternateIcon />} disabled={room <= 0}>
          {t('itemImage.attach')}
          <input
            hidden
            multiple
            type="file"
            accept="image/*,.heic,.heif"
            disabled={room <= 0}
            onChange={(e) => {
              const files = Array.from(e.target.files ?? []);
              if (files.length > 0) add(files);
              e.target.value = '';
            }}
          />
        </Button>
        {immich?.connected && (
          <Button size="small" startIcon={<PhotoLibraryIcon />} disabled={room <= 0} onClick={() => setImmichOpen(true)}>
            {t('immich.photos.pick')}
          </Button>
        )}
      </Box>
      <Typography variant="caption" component="p" role={leftOut ? 'alert' : undefined} color={leftOut ? 'error' : 'text.secondary'}>
        {leftOut || room <= 0 ? t('itemImage.limit', { max: MAX_ITEM_IMAGES }) : t('itemImage.dropHint')}
      </Typography>
      {immich?.connected && (
        <ImmichPhotoDialog
          open={immichOpen}
          onClose={() => setImmichOpen(false)}
          onPick={add}
          max={room}
          from={from}
          // An end date before the date is a mistake the form itself points out.
          to={from && to && to >= from ? to : undefined}
          contactId={contactId}
        />
      )}
      <ImageLightbox srcs={viewable.map((image) => src(image, 'full')!)} index={viewed} onChange={setViewed} />
    </Box>
  );
}
