import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link as RouterLink, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Autocomplete,
  Avatar,
  Box,
  Button,
  Card,
  Chip,
  CircularProgress,
  Divider,
  IconButton,
  Link,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteIcon from '@mui/icons-material/Delete';
import EditIcon from '@mui/icons-material/Edit';
import PersonRemoveIcon from '@mui/icons-material/PersonRemove';
import { Circle, createCircle, deleteCircle, updateCircle } from './api/circles';
import { Contact, bulkUpdateContacts, getCircleContacts } from './api/contacts';
import CircleDialog, { CircleFormValues } from './components/CircleDialog';
import CircleDot from './components/CircleDot';
import { useConfirm } from './components/ConfirmDialog';
import { useCircles } from './hooks/useCircles';
import { useContactSearch } from './hooks/useContactSearch';
import { useSnackbar } from './context/SnackbarContext';
import { contactDisplayName, contactInitial } from './utils/contactName';
import { getErrorMessage, handleFetchError } from './utils/errorHandler';
import { thumbnailSrc } from './utils/thumbnail';

const contactLabel = (contact: Contact) => contactDisplayName(contact, { nickname: true });

export default function CirclesPage() {
  const { t } = useTranslation();
  const { showSuccess, showError } = useSnackbar();
  const { confirm, confirmDialog } = useConfirm();
  const { data: circles, loading, error, refetch } = useCircles();
  const [searchParams, setSearchParams] = useSearchParams();
  const selectedName = searchParams.get('circle') ?? '';
  // The circle in the address, or the first one while the address names none (or one that is gone).
  const selected = useMemo(
    () => circles.find((c) => c.name === selectedName) ?? circles[0] ?? null,
    [circles, selectedName]
  );
  const select = useCallback(
    (name: string) => setSearchParams(name ? { circle: name } : {}, { replace: true }),
    [setSearchParams]
  );

  const [members, setMembers] = useState<Contact[]>([]);
  const [membersLoading, setMembersLoading] = useState(false);
  const membersRequest = useRef(0);
  const [busy, setBusy] = useState(false);
  const [dialog, setDialog] = useState<{ open: boolean; circle: Circle | null }>({ open: false, circle: null });
  const [toAdd, setToAdd] = useState<Contact[]>([]);
  const { options, loading: searching, search, setSearch } = useContactSearch(selected !== null);

  const circleName = selected?.name;
  const loadMembers = useCallback(async () => {
    const requestId = membersRequest.current + 1;
    membersRequest.current = requestId;
    if (!circleName) {
      setMembers([]);
      return;
    }
    setMembersLoading(true);
    try {
      const contacts = await getCircleContacts(circleName);
      if (membersRequest.current === requestId) setMembers(contacts);
    } catch (err) {
      if (membersRequest.current === requestId) {
        setMembers([]);
        showError(handleFetchError(err, 'loading circle contacts'));
      }
    } finally {
      if (membersRequest.current === requestId) setMembersLoading(false);
    }
  }, [circleName, showError]);

  useEffect(() => {
    setToAdd([]);
    loadMembers();
  }, [loadMembers]);

  // Runs one change, reports it, and reloads the circles and the members.
  const run = async (action: () => Promise<unknown>, done: string) => {
    setBusy(true);
    try {
      await action();
      showSuccess(done);
    } catch (err) {
      showError(getErrorMessage(err));
    } finally {
      await Promise.all([refetch(), loadMembers()]);
      setBusy(false);
    }
  };

  // The dialog shows a failure itself, so this one throws.
  const handleSave = async (values: CircleFormValues) => {
    const editing = dialog.circle;
    if (editing) {
      await updateCircle({
        name: editing.name,
        new_name: values.name !== editing.name ? values.name : undefined,
        color: values.color,
        description: values.description,
      });
    } else {
      await createCircle({ ...values });
    }
    select(values.name);
    await refetch();
    showSuccess(t(editing ? 'circles.saved' : 'circles.created', { name: values.name }));
  };

  const handleDelete = async (circle: Circle) => {
    const message = t('circles.deleteConfirm', { name: circle.name, count: circle.contact_count });
    if (await confirm({ message, confirmLabel: t('common.delete'), destructive: true })) {
      // The address keeps naming the circle until it is gone: a failed delete stays on it.
      await run(async () => {
        await deleteCircle(circle.name);
        select('');
      }, t('circles.deleted', { name: circle.name }));
    }
  };

  const handleAdd = async (circle: Circle) => {
    const ids = toAdd.map((c) => c.ID);
    // The picked contacts stay until they are added: a failed request loses none.
    await run(async () => {
      await bulkUpdateContacts({ contact_ids: ids, add_circles: [circle.name] });
      setToAdd([]);
    }, t('circles.membersAdded', { count: ids.length, name: circle.name }));
  };

  const handleRemove = (circle: Circle, contact: Contact) =>
    run(
      () => bulkUpdateContacts({ contact_ids: [contact.ID], remove_circles: [circle.name] }),
      t('circles.memberRemoved', { contact: contactLabel(contact), name: circle.name })
    );

  const memberIds = useMemo(() => new Set(members.map((m) => m.ID)), [members]);

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Stack direction="row" spacing={2} sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
        <Typography variant="h5">{t('circles.title')}</Typography>
        <Button
          variant="contained"
          startIcon={<AddIcon />}
          onClick={() => setDialog({ open: true, circle: null })}
          sx={{ whiteSpace: 'nowrap' }}
        >
          {t('circles.new')}
        </Button>
      </Stack>
      <Typography sx={{ color: 'text.secondary', mt: 1, mb: 2 }}>{t('circles.intro')}</Typography>

      {error && <Alert severity="error">{error}</Alert>}
      {loading && circles.length === 0 && <CircularProgress />}
      {!loading && !error && circles.length === 0 && <Alert severity="info">{t('circles.empty')}</Alert>}

      {selected && (
        <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: '300px 1fr' }, gap: 2, alignItems: 'start' }}>
          <Card variant="outlined">
            <List disablePadding aria-label={t('circles.title')}>
              {circles.map((circle) => (
                <ListItemButton
                  key={circle.name}
                  selected={circle.name === selected.name}
                  onClick={() => select(circle.name)}
                >
                  <ListItemIcon sx={{ minWidth: 28 }}>
                    <CircleDot color={circle.color} size={12} />
                  </ListItemIcon>
                  <ListItemText primary={circle.name} slotProps={{ primary: { noWrap: true } }} />
                  <Typography variant="body2" sx={{ color: 'text.secondary', ml: 1 }}>
                    {circle.contact_count}
                  </Typography>
                </ListItemButton>
              ))}
            </List>
          </Card>

          <Card variant="outlined" sx={{ p: 2, minWidth: 0 }}>
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
              <CircleDot color={selected.color} size={16} />
              <Typography variant="h6" component="h2" noWrap sx={{ flex: 1, minWidth: 0 }}>
                {selected.name}
              </Typography>
              <Tooltip title={t('common.edit')}>
                <IconButton aria-label={t('common.edit')} disabled={busy} onClick={() => setDialog({ open: true, circle: selected })}>
                  <EditIcon />
                </IconButton>
              </Tooltip>
              <Tooltip title={t('common.delete')}>
                <IconButton aria-label={t('common.delete')} color="error" disabled={busy} onClick={() => handleDelete(selected)}>
                  <DeleteIcon />
                </IconButton>
              </Tooltip>
            </Stack>
            {selected.description && (
              <Typography sx={{ mt: 1, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{selected.description}</Typography>
            )}
            <Typography variant="body2" sx={{ color: 'text.secondary', mt: 1 }}>
              {t('circles.contactCount', { count: selected.contact_count })}
            </Typography>

            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ mt: 2, alignItems: { sm: 'flex-start' } }}>
              <Autocomplete
                multiple
                fullWidth
                size="small"
                options={options.filter((o) => !memberIds.has(o.ID))}
                getOptionLabel={contactLabel}
                value={toAdd}
                onChange={(_, next) => setToAdd(next)}
                onInputChange={(_, value) => setSearch(value)}
                inputValue={search}
                loading={searching}
                filterOptions={(x) => x}
                isOptionEqualToValue={(option, value) => option.ID === value.ID}
                renderInput={(params) => <TextField {...params} label={t('circles.addContacts')} />}
                renderValue={(value, getItemProps) =>
                  value.map((c, index) => <Chip size="small" label={contactLabel(c)} {...getItemProps({ index })} key={c.ID} />)
                }
              />
              <Button
                variant="outlined"
                disabled={busy || toAdd.length === 0}
                onClick={() => handleAdd(selected)}
                sx={{ whiteSpace: 'nowrap' }}
              >
                {t('common.add')}
              </Button>
            </Stack>

            <Box sx={{ mt: 2 }}>
              {membersLoading && members.length === 0 && <CircularProgress size={24} />}
              {!membersLoading && members.length === 0 && (
                <Typography sx={{ color: 'text.secondary' }}>{t('circles.noContacts')}</Typography>
              )}
              {members.length > 0 && (
                <Stack divider={<Divider />}>
                  {members.map((contact) => (
                    <Stack key={contact.ID} direction="row" spacing={1.5} sx={{ alignItems: 'center', py: 1 }}>
                      <Avatar src={thumbnailSrc(contact.photo_thumbnail)} sx={{ width: 36, height: 36 }}>
                        {contactInitial(contact)}
                      </Avatar>
                      <Link
                        component={RouterLink}
                        to={`/contacts/${contact.ID}`}
                        underline="hover"
                        color="inherit"
                        noWrap
                        sx={{ flex: 1, minWidth: 0 }}
                      >
                        {contactLabel(contact)}
                      </Link>
                      <Tooltip title={t('circles.removeContact')}>
                        <IconButton
                          size="small"
                          aria-label={t('circles.removeContactNamed', { contact: contactLabel(contact) })}
                          disabled={busy}
                          onClick={() => handleRemove(selected, contact)}
                        >
                          <PersonRemoveIcon fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    </Stack>
                  ))}
                </Stack>
              )}
            </Box>
          </Card>
        </Box>
      )}

      <CircleDialog
        open={dialog.open}
        circle={dialog.circle}
        onClose={() => setDialog((d) => ({ ...d, open: false }))}
        onSave={handleSave}
      />
      {confirmDialog}
    </Box>
  );
}
