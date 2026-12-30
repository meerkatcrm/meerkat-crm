import { Box } from '@mui/material';

/** The colour of a circle as a dot. A circle without a colour gets an empty ring. */
// className lets a Chip place it as its icon.
export default function CircleDot({ color, size = 10, className }: { color?: string; size?: number; className?: string }) {
  return (
    <Box
      component="span"
      className={className}
      aria-hidden
      sx={{
        display: 'inline-block',
        flexShrink: 0,
        width: size,
        height: size,
        borderRadius: '50%',
        bgcolor: color || 'transparent',
        border: color ? 'none' : '1px solid',
        borderColor: 'text.disabled',
      }}
    />
  );
}
