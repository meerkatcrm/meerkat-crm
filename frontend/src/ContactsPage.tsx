import { useEffect, useLayoutEffect, useState, useMemo, useRef, useCallback } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { useContacts } from './hooks/useContacts';
import { getCircles, getContacts } from './api/contacts';
import { circleColors, useCircles } from './hooks/useCircles';
import { getCurrentUser } from './api/admin';
import { resolveEnabledFields, ContactFieldKey } from './contactFields';
import AddContactDialog from './components/AddContactDialog';
import ImportContactsDialog from './components/ImportContactsDialog';
import BulkEditContactsDialog from './components/BulkEditContactsDialog';
import ContactsToolbar, { type Density, type FilterChange } from './components/ContactsToolbar';
import { ContactListNav, isNavigableSort } from './contactListNav';
import { useSnackbar } from './context/SnackbarContext';
import { getErrorMessage } from './utils/errorHandler';
import {
  Box,
  Typography,
  Chip,
  Stack,
  Pagination,
  Button,
  Checkbox
} from '@mui/material';
import EditIcon from '@mui/icons-material/Edit';
import { ContactListSkeleton } from './components/LoadingSkeletons';
import ContactRow from './components/ContactRow';

// Mirrors models.MaxBulkContacts on the server
const MAX_BULK_CONTACTS = 1000;

export default function ContactsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const searchQuery = searchParams.get('search') || '';
  const page = parseInt(searchParams.get('page') || '1', 10);
  // The filters live in the URL, so they survive a reload, going back and sharing
  const selectedCircles = [...new Set(searchParams.getAll('circle').filter(Boolean))];
  const showArchived = searchParams.get('archived') === '1';
  const [circles, setCircles] = useState<string[]>([]);
  // Only for the colours of the chips: the names above also come from the bulk dialogs.
  const { data: circleDetails } = useCircles();
  const colors = useMemo(() => circleColors(circleDetails), [circleDetails]);
  // null until loaded
  const [sortOption, setSortOption] = useState(() => {
    return localStorage.getItem('contacts-sort-option') || 'id-desc';
  });
  const [density, setDensity] = useState<Density>(() =>
    localStorage.getItem('contacts-density') === 'compact' ? 'compact' : 'comfortable');
  const [addDialogOpen, setAddDialogOpen] = useState(false);
  const [importDialogOpen, setImportDialogOpen] = useState(false);
  const [customFieldNames, setCustomFieldNames] = useState<string[]>([]);
  const [enabledFields, setEnabledFields] = useState<Set<ContactFieldKey>>(() => resolveEnabledFields(null));
  const [selfContactId, setSelfContactId] = useState<number | null>(null);
  const [selectedIds, setSelectedIds] = useState<Set<number>>(() => new Set());
  const [selectingAll, setSelectingAll] = useState(false);
  const [bulkEditOpen, setBulkEditOpen] = useState(false);
  const { showError, showSuccess, showInfo } = useSnackbar();
  const pageSize = 25;

  // While searching, the default order is the best match first (the server ranks when no
  // sort is sent). Another order can be picked; it holds for that search only.
  const trimmedQuery = searchQuery.trim();
  const searching = trimmedQuery !== '';
  const [searchSort, setSearchSort] = useState({ query: trimmedQuery, option: 'relevance' });
  // Any change of the search, even back to an earlier term, starts at Best match again
  if (searchSort.query !== trimmedQuery) {
    setSearchSort({ query: trimmedQuery, option: 'relevance' });
  }
  const searchSortOption = searchSort.query === trimmedQuery ? searchSort.option : 'relevance';
  const activeSort = searching ? searchSortOption : sortOption;
  // Split on the last '-': field names have none, 'relevance' has no order
  const dash = activeSort.lastIndexOf('-');
  const sortField = dash < 0 ? activeSort : activeSort.slice(0, dash);
  const sortOrder = activeSort.slice(dash + 1);

  // Persist sort option to localStorage
  useEffect(() => {
    localStorage.setItem('contacts-sort-option', sortOption);
  }, [sortOption]);

  useEffect(() => {
    localStorage.setItem('contacts-density', density);
  }, [density]);

  // The URL as the last change left it. React Router hands the functional setSearchParams
  // the last rendered one, so a second change before the render would undo the first.
  const latestParams = useRef(searchParams);
  const { key: locationKey } = useLocation();
  useLayoutEffect(() => {
    latestParams.current = searchParams;
  }, [locationKey, searchParams]);

  const updateParams = useCallback((change: (params: URLSearchParams) => void, replace: boolean) => {
    const params = new URLSearchParams(latestParams.current);
    change(params);
    latestParams.current = params;
    setSearchParams(params, { replace });
  }, [setSearchParams]);

  // Helper to update page in URL
  const setPage = useCallback((newPage: number, replace = false) => {
    updateParams(params => {
      if (newPage === 1) {
        params.delete('page');
      } else {
        params.set('page', String(newPage));
      }
    }, replace);
  }, [updateParams]);

  // Writes one filter to the URL and goes back to the first page; empty values are left out.
  // A function gets the values the filter has now, to change one of them.
  const setFilter = useCallback((key: string, values: FilterChange, replace = false) => {
    updateParams(params => {
      const next = typeof values === 'function' ? values(params.getAll(key).filter(Boolean)) : values;
      params.delete(key);
      [next].flat().filter(Boolean).forEach(value => params.append(key, value));
      params.delete('page');
      // Any or all only means something between two circles
      if (params.getAll('circle').filter(Boolean).length < 2) params.delete('match');
    }, replace);
  }, [updateParams]);

  // The list's filters and order without paging: what "select all" and the detail
  // page's previous / next step through. Memoized to prevent infinite re-renders.
  const listParams = useMemo(() => ({
    search: searchQuery,
    circles: searchParams.getAll('circle').filter(Boolean),
    circleMatch: searchParams.get('match') === 'all' ? 'all' as const : undefined,
    sort: sortField === 'relevance' ? undefined : sortField,
    order: sortField === 'relevance' ? undefined : sortOrder,
    includeArchived: showArchived,
  }), [searchParams, searchQuery, sortField, sortOrder, showArchived]);

  const contactParams = useMemo(() => ({ ...listParams, page, limit: pageSize }), [listParams, page]);

  // Bumped whenever the selection is reset (other filters, Clear selection), so a
  // "select all" still collecting then knows its result is no longer wanted.
  const selectionEpoch = useRef(0);

  // Use custom hook for fetching contacts
  const { contacts, total: totalContacts, loading, settled, refetch } = useContacts(contactParams);

  // A page past the end (the list shrank, e.g. after a bulk archive or a delete) shows
  // nothing although earlier pages have contacts: go to the last page there is.
  useEffect(() => {
    if (!settled || page <= 1 || contacts.length > 0) return;
    const lastPage = Math.max(1, Math.ceil(totalContacts / pageSize));
    if (page > lastPage) setPage(lastPage, true);
  }, [settled, page, contacts.length, totalContacts, setPage]);

  // Fetch circles for filter and custom field names
  useEffect(() => {
    const fetchData = async () => {
      try {
        const [circlesData, user] = await Promise.all([
          getCircles(),
          getCurrentUser()
        ]);
        setCircles(Array.isArray(circlesData) ? circlesData : []);
        setCustomFieldNames(user.custom_field_names ?? []);
        setEnabledFields(resolveEnabledFields(user.enabled_contact_fields));
        setSelfContactId(user.self_contact_id ?? null);
      } catch (err) {
        console.error('Error fetching circles or custom field names:', err);
      }
    };
    fetchData();
  }, []);

  // A selection is made within one list: other filters would hide what it holds
  const filterKey = JSON.stringify([listParams.search, listParams.circles, listParams.circleMatch, activeSort, showArchived]);
  const prevFilterKey = useRef(filterKey);
  useEffect(() => {
    if (prevFilterKey.current === filterKey) return;
    prevFilterKey.current = filterKey;
    selectionEpoch.current++;
    setSelectedIds(new Set());
  }, [filterKey]);

  const changeSort = (option: string) => {
    if (searching) {
      setSearchSort({ query: trimmedQuery, option });
    } else {
      setSortOption(option);
    }
    // The sort is not in the URL, so this is no step to go back to
    if (page !== 1) setPage(1, true);
  };

  // Filter contacts by selected circle
  // With backend pagination, contacts are already filtered
  const filteredContacts = contacts;

  const handleContactAdded = (contactId: number) => {
    navigate(`/contacts/${contactId}`);
  };

  const refreshCircles = async () => {
    try {
      const data = await getCircles();
      setCircles(Array.isArray(data) ? data : []);
    } catch (err) {
      console.error('Error fetching circles:', err);
    }
  };

  const handleImportComplete = async () => {
    await refetch();
    await refreshCircles();
  };

  // Ticking by hand also drops a "select all" still collecting
  const toggleSelected = (id: number) => {
    selectionEpoch.current++;
    setSelectedIds(prev => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  };

  const pageIds = filteredContacts.map(c => c.ID);
  const pageAllSelected = pageIds.length > 0 && pageIds.every(id => selectedIds.has(id));
  const pageSomeSelected = pageIds.some(id => selectedIds.has(id));

  const togglePage = () => {
    selectionEpoch.current++;
    setSelectedIds(prev => {
      const next = new Set(prev);
      pageIds.forEach(id => (pageAllSelected ? next.delete(id) : next.add(id)));
      return next;
    });
  };

  // Collects the IDs of every contact matching the current filters, a page of the
  // largest size the server allows at a time.
  const selectAllMatching = async () => {
    const epoch = selectionEpoch.current;
    setSelectingAll(true);
    try {
      const ids = new Set<number>();
      const limit = 100;
      for (let p = 1; ids.size < MAX_BULK_CONTACTS; p++) {
        // A fixed order, whatever the list shows: pages of a random one would overlap
        const result = await getContacts({ ...listParams, sort: 'id', order: 'desc', page: p, limit });
        result.contacts.forEach(c => ids.add(c.ID));
        if (result.contacts.length < limit || p * limit >= result.total) break;
      }
      // The filters changed or the selection was cleared while the IDs were collected.
      // Turning the page doesn't matter: the IDs cover every page.
      if (selectionEpoch.current !== epoch) return;
      setSelectedIds(ids);
    } catch (err) {
      showError(getErrorMessage(err));
    } finally {
      setSelectingAll(false);
    }
  };

  const clearSelection = () => {
    selectionEpoch.current++;
    setSelectedIds(new Set());
  };

  const handleBulkEditComplete = async (updated: number, kept: number) => {
    setBulkEditOpen(false);
    clearSelection();
    if (updated > 0) {
      // Fewer updated than selected is no failure when the rest kept their own value.
      const success = t('contacts.bulkEdit.success', { count: updated });
      showSuccess(kept > 0 ? `${success} · ${t('contacts.bulkEdit.kept', { count: kept })}` : success);
    } else {
      showInfo(t('contacts.bulkEdit.noneChanged'));
    }
    await refetch();
    await refreshCircles();
  };

  // Previous / next on the detail page need a stable order; a random one isn't.
  const listNavFor = (index: number): ContactListNav | undefined =>
    isNavigableSort(listParams.sort)
      ? { params: listParams, index: (page - 1) * pageSize + index, total: totalContacts }
      : undefined;

  const circleLabel = selectedCircles.join(', ');

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Typography variant="h5" gutterBottom sx={{ mb: 2 }}>
        {t('contacts.title')}
      </Typography>
      <ContactsToolbar
        circles={circles}
        selectedCircles={selectedCircles}
        circleMatch={listParams.circleMatch ?? 'any'}
        sort={activeSort}
        searching={searching}
        showArchived={showArchived}
        density={density}
        onFilter={setFilter}
        onSortChange={changeSort}
        onDensityChange={setDensity}
        onImport={() => setImportDialogOpen(true)}
        onAdd={() => setAddDialogOpen(true)}
      />
      {(totalContacts > 0 || searchQuery || selectedCircles.length > 0) && (
        <Box sx={{ mb: 2, p: 1.5, bgcolor: 'action.hover', borderRadius: 1, display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
          <Typography variant="body2" sx={{ flexGrow: 1 }}>
            {searchQuery && circleLabel
              ? t('contacts.filteredBySearchAndCircle', { search: searchQuery, circle: circleLabel, count: totalContacts })
              : searchQuery
                ? t('contacts.filteredBySearch', { search: searchQuery, count: totalContacts })
                : circleLabel
                  ? t('contacts.filteredMessage', { count: totalContacts, circle: circleLabel })
                  : t('contacts.totalContacts', { count: totalContacts })
            }
          </Typography>
          {searchQuery && (
            <Chip 
              label={`"${searchQuery}"`} 
              size="small" 
              onDelete={() => setFilter('search', '')} 
            />
          )}
          {selectedCircles.map(circle => (
            <Chip
              key={circle}
              label={circle}
              size="small"
              onDelete={() => setFilter('circle', current => current.filter(c => c !== circle))}
            />
          ))}
        </Box>
      )}
      {selectedIds.size > 0 && (
        <Box
          sx={{
            mb: 2,
            p: 1,
            border: 1,
            borderColor: 'primary.main',
            borderRadius: 1,
            display: 'flex',
            alignItems: 'center',
            gap: 1,
            flexWrap: 'wrap',
          }}
        >
          <Checkbox
            checked={pageAllSelected}
            indeterminate={!pageAllSelected && pageSomeSelected}
            onChange={togglePage}
            disabled={pageIds.length === 0}
            slotProps={{ input: { 'aria-label': t('contacts.select.page') } }}
          />
          <Typography variant="body2" sx={{ flexGrow: 1 }}>
            {t('contacts.select.count', { count: selectedIds.size })}
          </Typography>
          {totalContacts > selectedIds.size && totalContacts <= MAX_BULK_CONTACTS && (
            <Button size="small" onClick={selectAllMatching} disabled={selectingAll}>
              {t('contacts.select.all', { count: totalContacts })}
            </Button>
          )}
          <Button size="small" onClick={clearSelection}>
            {t('contacts.select.clear')}
          </Button>
          <Button
            size="small"
            variant="contained"
            startIcon={<EditIcon />}
            disabled={selectedIds.size > MAX_BULK_CONTACTS}
            onClick={() => setBulkEditOpen(true)}
          >
            {t('contacts.select.edit')}
          </Button>
        </Box>
      )}
      {loading ? (
        <ContactListSkeleton count={10} compact={density === 'compact'} />
      ) : (
        <>
          <Stack spacing={density === 'compact' ? 1 : 2}>
            {filteredContacts.map((contact, index) => (
              <ContactRow
                key={contact.ID}
                contact={contact}
                compact={density === 'compact'}
                selected={selectedIds.has(contact.ID)}
                isSelf={contact.ID === selfContactId}
                searchTerm={trimmedQuery}
                colors={colors}
                listNav={listNavFor(index)}
                onToggle={toggleSelected}
                onCircleClick={circle => {
                  if (latestParams.current.getAll('circle').includes(circle)) return;
                  setFilter('circle', current => [...current, circle]);
                }}
              />
            ))}
          </Stack>
          {totalContacts > 0 && (
            <Box sx={{ display: 'flex', justifyContent: 'center', mt: 2 }}>
              <Pagination
                count={Math.max(1, Math.ceil(totalContacts / pageSize))}
                page={page}
                onChange={(_, value) => setPage(value)}
                color="primary"
                size="large"
              />
            </Box>
          )}
        </>
      )}
      <AddContactDialog
        open={addDialogOpen}
        onClose={() => setAddDialogOpen(false)}
        onContactAdded={handleContactAdded}
        availableCircles={circles}
        customFieldNames={customFieldNames}
        enabledFields={enabledFields}
      />
      <BulkEditContactsDialog
        open={bulkEditOpen}
        contactIds={[...selectedIds]}
        availableCircles={circles}
        enabledFields={enabledFields}
        onClose={() => setBulkEditOpen(false)}
        onComplete={handleBulkEditComplete}
      />
      <ImportContactsDialog
        open={importDialogOpen}
        onClose={() => setImportDialogOpen(false)}
        onImportComplete={handleImportComplete}
        availableCircles={circles}
      />
    </Box>
  );
}
