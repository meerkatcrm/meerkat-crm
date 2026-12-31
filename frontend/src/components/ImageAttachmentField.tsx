import { useEffect, useRef, useState } from 'react';
import { Box, Button, Typography } from '@mui/material';
import AddPhotoAlternateIcon from '@mui/icons-material/AddPhotoAlternate';
import PhotoLibraryIcon from '@mui/icons-material/PhotoLibrary';
import { useTranslation } from 'react-i18next';
import { imageUrl, MAX_ITEM_IMAGES, StagedImage } from '../api/images';
import { isDemoMode } from '../auth';
import ImageGrid from './ImageGrid';
import ImageLightbox from './ImageLightbox';
import ItemImages from './ItemImages';
import ImmichPhotoDialog from './ImmichPhotoDialog';
import { useImageFiles } from '../hooks/useImageFiles';
import { useImmichConnection } from '../hooks/useImmichConnection';
import { useDateFormat } from '../DateFormatProvider';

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
        <ImageGrid
          label={t('itemImage.list')}
          images={value.map((image, index) => ({
            key: image instanceof File ? (urls.get(image) ?? `${image.name}-${index}`) : image,
            src: src(image, 'thumbnail'),
            placeholder: !noPreview.includes(image)
              ? undefined
              : image instanceof File
                ? t('itemImage.noPreview', { name: image.name })
                : t('itemImage.loadError'),
          }))}
          onView={(index) => setViewed(viewable.indexOf(value[index]))}
          onRemove={remove}
          onMove={swap}
          onLoadError={(index) => setNoPreview((prev) => [...prev, value[index]])}
        />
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
