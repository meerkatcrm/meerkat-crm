import { useRef } from 'react';
import { Box, Dialog, IconButton, Typography } from '@mui/material';
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft';
import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import CloseIcon from '@mui/icons-material/Close';
import { useTranslation } from 'react-i18next';

interface ImageLightboxProps {
  srcs: string[];
  /** A line of text below each image. */
  captions?: string[];
  /** The image shown; null closes the lightbox. */
  index: number | null;
  onChange: (index: number | null) => void;
}

const SWIPE_PX = 50;
const buttonSx = {
  color: 'common.white',
  bgcolor: 'rgba(0, 0, 0, 0.5)',
  '&:hover': { bgcolor: 'rgba(0, 0, 0, 0.7)' },
} as const;

/** Shows images full size, one at a time: arrow keys, buttons or a swipe go to the next. */
export default function ImageLightbox({ srcs, captions, index, onChange }: ImageLightboxProps) {
  const { t } = useTranslation();
  const touchStart = useRef<{ x: number; y: number } | null>(null);
  const open = index !== null && index < srcs.length;
  const several = srcs.length > 1;
  const step = (by: number) => several && open && onChange((index + by + srcs.length) % srcs.length);

  return (
    <Dialog
      open={open}
      onClose={() => onChange(null)}
      fullScreen
      onKeyDown={(e) => {
        if (e.key === 'ArrowLeft') step(-1);
        if (e.key === 'ArrowRight') step(1);
      }}
      slotProps={{ paper: { 'aria-label': t('itemImage.viewer'), sx: { bgcolor: 'rgba(0, 0, 0, 0.92)', backgroundImage: 'none' } } }}
    >
      {open && (
        <Box
          onClick={() => onChange(null)}
          onTouchStart={(e) => {
            // Two fingers zoom.
            touchStart.current = e.touches.length === 1 ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null;
          }}
          onTouchEnd={(e) => {
            const start = touchStart.current;
            touchStart.current = null;
            if (!start) return;
            const x = e.changedTouches[0].clientX - start.x;
            const y = e.changedTouches[0].clientY - start.y;
            if (Math.abs(x) > SWIPE_PX && Math.abs(x) > Math.abs(y)) step(x < 0 ? 1 : -1);
          }}
          sx={{ position: 'relative', width: '100%', height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center' }}
        >
          <Box
            component="img"
            key={srcs[index]}
            src={srcs[index]}
            alt={several ? t('itemImage.altNumber', { number: index + 1 }) : t('itemImage.alt')}
            onClick={(e: React.MouseEvent) => e.stopPropagation()}
            sx={{ maxWidth: '100%', maxHeight: '100%', objectFit: 'contain' }}
          />
          <IconButton autoFocus aria-label={t('common.close')} sx={{ ...buttonSx, position: 'absolute', top: 8, right: 8 }}>
            <CloseIcon />
          </IconButton>
          {several && (
            <>
              <IconButton
                aria-label={t('itemImage.previous')}
                onClick={(e) => {
                  e.stopPropagation();
                  step(-1);
                }}
                sx={{ ...buttonSx, position: 'absolute', left: 8 }}
              >
                <ChevronLeftIcon />
              </IconButton>
              <IconButton
                aria-label={t('itemImage.next')}
                onClick={(e) => {
                  e.stopPropagation();
                  step(1);
                }}
                sx={{ ...buttonSx, position: 'absolute', right: 8 }}
              >
                <ChevronRightIcon />
              </IconButton>
            </>
          )}
          {(several || captions) && (
            <Typography
              variant="body2"
              aria-live="polite"
              sx={{ ...buttonSx, position: 'absolute', bottom: 12, maxWidth: '90%', px: 1, borderRadius: 1, textAlign: 'center' }}
            >
              {several && `${index + 1} / ${srcs.length}`}
              {captions && (
                <Box component="span" sx={{ display: 'block' }}>
                  {captions[index]}
                </Box>
              )}
            </Typography>
          )}
        </Box>
      )}
    </Dialog>
  );
}
