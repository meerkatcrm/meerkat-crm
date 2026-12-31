import { ReactNode } from 'react';
import { Box, ButtonBase, IconButton, Typography } from '@mui/material';
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft';
import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import CloseIcon from '@mui/icons-material/Close';
import { useTranslation } from 'react-i18next';

const TILE = 112;

export interface GridImage {
  key: string | number;
  /** The thumbnail; without one the tile stays empty. */
  src?: string;
  /** Shown in place of a picture that cannot be displayed. */
  placeholder?: string;
}

interface ImageGridProps {
  images: GridImage[];
  label: string;
  disabled?: boolean;
  onView: (index: number) => void;
  onRemove: (index: number) => void;
  onMove: (from: number, to: number) => void;
  onLoadError?: (index: number) => void;
  /** What goes between the two arrows of an image; its number by default. */
  middle?: (index: number) => ReactNode;
}

/** Images to view, put in order and remove. */
export default function ImageGrid({ images, label, disabled, onView, onRemove, onMove, onLoadError, middle }: ImageGridProps) {
  const { t } = useTranslation();
  return (
    <Box component="ul" aria-label={label} sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, m: 0, mb: 1, p: 0, listStyle: 'none' }}>
      {images.map((image, index) => {
        const number = index + 1;
        return (
          <Box
            component="li"
            key={image.key}
            sx={{ width: TILE, borderRadius: 1, overflow: 'hidden', border: 1, borderColor: 'divider' }}
          >
            <Box sx={{ position: 'relative', height: TILE, bgcolor: 'action.hover' }}>
              {image.placeholder ? (
                <Typography variant="caption" component="p" sx={{ p: 1, pr: 4, color: 'text.secondary', overflowWrap: 'anywhere' }}>
                  {image.placeholder}
                </Typography>
              ) : (
                image.src && (
                  <ButtonBase
                    aria-label={t('itemImage.altNumber', { number })}
                    onClick={() => onView(index)}
                    sx={{ width: '100%', height: '100%', cursor: 'zoom-in' }}
                  >
                    <Box
                      component="img"
                      src={image.src}
                      alt=""
                      onError={() => onLoadError?.(index)}
                      sx={{ width: '100%', height: '100%', objectFit: 'cover' }}
                    />
                  </ButtonBase>
                )
              )}
              <IconButton
                size="small"
                disabled={disabled}
                aria-label={t('itemImage.removeNumber', { number })}
                title={t('itemImage.remove')}
                onClick={() => onRemove(index)}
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
            {(images.length > 1 || middle) && (
              <Box sx={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <IconButton
                  size="small"
                  disabled={disabled || index === 0}
                  aria-label={t('itemImage.moveEarlier', { number })}
                  onClick={() => onMove(index, index - 1)}
                >
                  <ChevronLeftIcon fontSize="small" />
                </IconButton>
                {middle ? (
                  middle(index)
                ) : (
                  <Typography variant="caption" color="text.secondary">
                    {number}
                  </Typography>
                )}
                <IconButton
                  size="small"
                  disabled={disabled || index === images.length - 1}
                  aria-label={t('itemImage.moveLater', { number })}
                  onClick={() => onMove(index, index + 1)}
                >
                  <ChevronRightIcon fontSize="small" />
                </IconButton>
              </Box>
            )}
          </Box>
        );
      })}
    </Box>
  );
}
