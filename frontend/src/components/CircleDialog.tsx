import { useEffect, useRef, useState } from 'react';
import type { KeyboardEvent } from 'react';
import { Box, Button, ButtonBase, DialogActions, DialogContent, DialogTitle, TextField, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import { useTranslation } from 'react-i18next';
import AppDialog from './AppDialog';
import { Circle } from '../api/circles';
import { getErrorMessage } from '../utils/errorHandler';

/** The colours a circle can have. The first, empty one is "no colour". */
export const CIRCLE_COLORS = [
  '', '#d32f2f', '#ed6c02', '#f9a825', '#2e7d32', '#00897b',
  '#0288d1', '#1976d2', '#5e35b1', '#c2185b', '#6d4c41', '#546e7a',
];

export interface CircleFormValues {
  name: string;
  color: string;
  description: string;
}

interface CircleDialogProps {
  open: boolean;
  onClose: () => void;
  onSave: (values: CircleFormValues) => Promise<void>;
  /** The circle to edit; without one the dialog creates a circle. */
  circle?: Circle | null;
}

export default function CircleDialog({ open, onClose, onSave, circle }: CircleDialogProps) {
  const { t } = useTranslation();
  const [name, setName] = useState('');
  const [color, setColor] = useState('');
  const [description, setDescription] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open) return;
    setName(circle?.name ?? '');
    setColor(circle?.color ?? '');
    setDescription(circle?.description ?? '');
    setError('');
  }, [open, circle]);

  // A colour set elsewhere (the API) that is not in the palette stays selectable.
  const colors = CIRCLE_COLORS.includes(color.toLowerCase()) ? CIRCLE_COLORS : [...CIRCLE_COLORS, color];

  const selectedIndex = Math.max(0, colors.findIndex((option) => option.toLowerCase() === color.toLowerCase()));
  const swatches = useRef<(HTMLButtonElement | null)[]>([]);
  const handleColorKey = (event: KeyboardEvent) => {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.key];
    if (!step) return;
    event.preventDefault();
    const next = (selectedIndex + step + colors.length) % colors.length;
    setColor(colors[next]);
    swatches.current[next]?.focus();
  };

  const handleSave = async () => {
    if (!name.trim()) {
      setError(t('circles.nameRequired'));
      return;
    }
    setSaving(true);
    try {
      await onSave({ name: name.trim(), color, description: description.trim() });
      onClose();
    } catch (err) {
      setError(getErrorMessage(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <AppDialog open={open} onClose={onClose} busy={saving} maxWidth="xs" fullWidth>
      <DialogTitle>{circle ? t('circles.editTitle') : t('circles.newTitle')}</DialogTitle>
      <DialogContent>
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2, pt: 1 }}>
          <TextField
            label={t('circles.name')}
            value={name}
            onChange={(e) => { setName(e.target.value); setError(''); }}
            slotProps={{ htmlInput: { maxLength: 100 } }}
            autoFocus
            fullWidth
          />
          <Box>
            <Typography variant="body2" id="circle-color-label" sx={{ color: 'text.secondary', mb: 0.5 }}>
              {t('circles.color')}
            </Typography>
            {/* A radio group: Tab reaches the chosen colour, the arrow keys move the choice. */}
            <Box
              role="radiogroup"
              aria-labelledby="circle-color-label"
              onKeyDown={handleColorKey}
              sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}
            >
              {colors.map((option, index) => {
                const selected = index === selectedIndex;
                return (
                  <ButtonBase
                    key={option || 'none'}
                    ref={(el: HTMLButtonElement | null) => { swatches.current[index] = el; }}
                    role="radio"
                    aria-checked={selected}
                    aria-label={option || t('circles.noColor')}
                    tabIndex={selected ? 0 : -1}
                    onClick={() => setColor(option)}
                    sx={{
                      width: 28,
                      height: 28,
                      borderRadius: '50%',
                      bgcolor: option || 'transparent',
                      border: option ? 'none' : '1px dashed',
                      borderColor: 'text.disabled',
                      color: option ? '#fff' : 'text.secondary',
                      outline: selected ? '2px solid' : 'none',
                      outlineColor: 'text.primary',
                      outlineOffset: 2,
                    }}
                  >
                    {selected && <CheckIcon sx={{ fontSize: 18 }} />}
                  </ButtonBase>
                );
              })}
            </Box>
          </Box>
          <TextField
            label={t('circles.description')}
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            slotProps={{ htmlInput: { maxLength: 2000 } }}
            multiline
            minRows={2}
            fullWidth
          />
          {circle && name.trim() !== circle.name && name.trim() !== '' && (
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              {t('circles.renameHint', { count: circle.contact_count })}
            </Typography>
          )}
          {error && (
            <Box role="alert" sx={{ color: 'error.main', fontSize: '0.875rem' }}>{error}</Box>
          )}
        </Box>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={saving}>{t('common.cancel')}</Button>
        <Button onClick={handleSave} variant="contained" disabled={saving}>
          {saving ? t('common.saving') : t('common.save')}
        </Button>
      </DialogActions>
    </AppDialog>
  );
}
