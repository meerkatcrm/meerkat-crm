import { useState } from 'react';
import { Box, ButtonBase } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { imageUrl } from '../api/images';
import ImageLightbox from './ImageLightbox';

const TILE = 96;
// More than this and the images push the text around them off the screen.
const MAX_TILES = 6;

/** The images of a note or activity in a list; a click shows them full size. */
export default function ItemImages({ ids }: { ids?: number[] }) {
  const { t } = useTranslation();
  const [index, setIndex] = useState<number | null>(null);
  // A plain <img> cannot tell a 401 (expired session) from a missing file;
  // either way, show nothing rather than a broken-image icon.
  const [failed, setFailed] = useState<number[]>([]);
  const images = (ids ?? []).filter((id) => !failed.includes(id));
  if (images.length === 0) return null;

  const tiles = images.slice(0, MAX_TILES);
  const hidden = images.length - tiles.length;
  const single = images.length === 1;

  return (
    <>
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5, mt: 1 }}>
        {tiles.map((id, i) => (
          <ButtonBase
            key={id}
            aria-label={single ? t('itemImage.alt') : t('itemImage.altNumber', { number: i + 1 })}
            onClick={() => setIndex(i)}
            sx={{ position: 'relative', borderRadius: 1, overflow: 'hidden', cursor: 'zoom-in', maxWidth: '100%' }}
          >
            <Box
              component="img"
              src={imageUrl(id, 'thumbnail')}
              alt=""
              loading="lazy"
              onError={() => setFailed((prev) => [...prev, id])}
              sx={
                single
                  ? { display: 'block', maxWidth: '100%', maxHeight: 200 }
                  : { display: 'block', width: TILE, height: TILE, objectFit: 'cover' }
              }
            />
            {hidden > 0 && i === tiles.length - 1 && (
              <Box
                sx={{
                  position: 'absolute',
                  inset: 0,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  bgcolor: 'rgba(0, 0, 0, 0.55)',
                  color: 'common.white',
                  typography: 'h6',
                }}
              >
                +{hidden}
              </Box>
            )}
          </ButtonBase>
        ))}
      </Box>
      <ImageLightbox srcs={images.map((id) => imageUrl(id))} index={index} onChange={setIndex} />
    </>
  );
}
