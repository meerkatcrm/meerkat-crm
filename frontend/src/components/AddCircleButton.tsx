import { useEffect, useRef, useState } from 'react';
import { Button, Menu, MenuItem } from '@mui/material';
import GroupAddIcon from '@mui/icons-material/GroupAdd';
import { useTranslation } from 'react-i18next';
import { Contact, getCircleContacts, getCircles } from '../api/contacts';
import { handleFetchError } from '../utils/errorHandler';

/** Merges `added` into `selected`, skipping contacts that are already there. */
export function addContacts<T extends { ID: number }>(selected: T[], added: T[]): T[] {
  return [...selected, ...added.filter((a) => !selected.some((s) => s.ID === a.ID))];
}

/**
 * Shortcut for a multi-contact picker: pick a circle and get all its contacts.
 * Renders nothing while the user has no circles. `onLoadingChange` tells the caller when
 * contacts are on their way, so it can hold its Save until they are in.
 */
export default function AddCircleButton({ onAdd, onLoadingChange }: {
  onAdd: (contacts: Contact[]) => void;
  onLoadingChange?: (loading: boolean) => void;
}) {
  const { t } = useTranslation();
  const [circles, setCircles] = useState<string[]>([]);
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [loading, setLoading] = useState(false);
  // The contacts arrive after a request; by then the caller may have re-rendered
  // with a newer selection, so the latest callback is the one to call.
  const onAddRef = useRef(onAdd);
  const onLoadingChangeRef = useRef(onLoadingChange);
  useEffect(() => {
    onAddRef.current = onAdd;
    onLoadingChangeRef.current = onLoadingChange;
  });
  useEffect(() => {
    onLoadingChangeRef.current?.(loading);
    return () => onLoadingChangeRef.current?.(false);
  }, [loading]);
  // Closing the dialog unmounts this button; contacts that arrive afterwards must not
  // land in the dialog's next session.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true; // StrictMode runs the cleanup once before the real mount
    return () => {
      mounted.current = false;
    };
  }, []);

  useEffect(() => {
    getCircles()
      .then((names) => setCircles([...names].sort((a, b) => a.localeCompare(b))))
      .catch((err) => handleFetchError(err, 'loading circles'));
  }, []);

  const handlePick = async (circle: string) => {
    setAnchor(null);
    setLoading(true);
    try {
      const contacts = await getCircleContacts(circle);
      if (mounted.current) onAddRef.current(contacts);
    } catch (err) {
      handleFetchError(err, 'loading circle contacts');
    } finally {
      if (mounted.current) setLoading(false);
    }
  };

  if (circles.length === 0) return null;

  return (
    <>
      <Button
        size="small"
        startIcon={<GroupAddIcon />}
        onClick={(e) => setAnchor(e.currentTarget)}
        loading={loading}
        // Sits right under the picker it fills, closer than the dialog's field spacing.
        sx={{ alignSelf: 'flex-start', mt: -1 }}
      >
        {t('activityDialog.addCircle')}
      </Button>
      <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
        {circles.map((circle) => (
          <MenuItem key={circle} onClick={() => handlePick(circle)}>
            {circle}
          </MenuItem>
        ))}
      </Menu>
    </>
  );
}
