import { useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Autocomplete, IconButton, InputAdornment, ListSubheader, TextField, Typography } from '@mui/material';
import SearchIcon from '@mui/icons-material/Search';
import ClearIcon from '@mui/icons-material/Clear';
import { SEARCH_GROUPS, SearchGroupName } from '../api/search';
import { useDebouncedValue } from '../hooks/useDebounce';
import { MIN_SEARCH_CHARS, useSearch } from '../hooks/useSearch';
import { hitPath, hitsOf, SearchHit, SearchHitText, searchPath } from './SearchHit';

const DEBOUNCE_MS = 300;
// Per group; the page of all results has the rest.
const LIMITS: Record<SearchGroupName, number> = { contacts: 5, notes: 3, activities: 3, gifts: 3 };

// A result, the link to the page of all results, or the line that says nothing was found
type Option = SearchHit | { group: 'all' | 'none' };

const iconButtonSx = { color: 'rgba(255, 255, 255, 0.7)', p: 0.5 };

/** The search box of the app bar: a quick jump to a contact, note, activity or gift. */
export default function HeaderSearch() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const [query, setQuery] = useState('');
  const term = query.trim();
  const debounced = useDebouncedValue(term, DEBOUNCE_MS);
  // Cleared at once, searched after a pause
  const { data, loading } = useSearch(term.length < MIN_SEARCH_CHARS ? '' : debounced, { limit: LIMITS.contacts });

  // A quick jump, not a filter of the page: leaving the page discards it. `open` empties the box
  // itself, and its page can arrive later: text typed in the meantime is the next search.
  const opening = useRef(false);
  useEffect(() => {
    if (!opening.current) setQuery('');
    opening.current = false;
  }, [location.key]);

  const options: Option[] = [];
  if (data) {
    SEARCH_GROUPS.forEach((group) => options.push(...hitsOf(data, group, LIMITS[group])));
    options.push({ group: options.length > 0 ? 'all' : 'none' });
  }

  const open = (path: string) => {
    opening.current = true;
    navigate(path);
    setQuery('');
  };

  return (
    <Autocomplete<Option, false, false, true>
      freeSolo
      clearOnEscape
      size="small"
      options={options}
      value={null}
      inputValue={query}
      loading={loading}
      loadingText={t('search.searching')}
      filterOptions={(all) => all}
      // Wider than the box, and tall enough for the groups
      slotProps={{
        popper: { placement: 'bottom-end', sx: { minWidth: { xs: 280, sm: 360 } } },
        listbox: { sx: { maxHeight: '75vh' } },
      }}
      groupBy={(option) => option.group}
      getOptionLabel={() => ''}
      getOptionKey={(option) => (typeof option === 'string' || !('item' in option) ? '' : `${option.group}-${option.item.id}`)}
      getOptionDisabled={(option) => option.group === 'none'}
      onInputChange={(_, value, reason) => {
        if (reason !== 'reset') setQuery(value);
      }}
      onChange={(_, value) => {
        // Enter on the typed text, or a click on a result
        if (typeof value === 'string' || (value && !('item' in value))) {
          if (term) open(searchPath(term));
        } else if (value) {
          open(hitPath(value, term));
        }
      }}
      renderGroup={({ key, group, children }) => (
        <li key={key}>
          {group in LIMITS && (
            <ListSubheader component="div" sx={{ lineHeight: '32px', fontWeight: 600 }}>
              {t(`search.${group}`)} ({data?.[group as SearchGroupName]?.total ?? 0})
            </ListSubheader>
          )}
          <ul style={{ padding: 0 }}>{children}</ul>
        </li>
      )}
      renderOption={({ key, ...props }, option) => (
        <li key={key} {...props}>
          {'item' in option ? (
            <SearchHitText hit={option} />
          ) : (
            <Typography variant="body2" sx={{ color: option.group === 'all' ? 'primary.main' : 'text.secondary' }}>
              {t(option.group === 'all' ? 'search.showAll' : 'search.noResults', { query: term })}
            </Typography>
          )}
        </li>
      )}
      renderInput={(params) => (
        <TextField
          {...params}
          placeholder={t('search.placeholder')}
          variant="outlined"
          sx={{
            width: { xs: 135, sm: 200, md: 250 },
            mr: { xs: 1, sm: 2 },
            '& .MuiOutlinedInput-root': {
              backgroundColor: 'rgba(255, 255, 255, 0.15)',
              '&:hover': { backgroundColor: 'rgba(255, 255, 255, 0.25)' },
              '& fieldset': { borderColor: 'rgba(255, 255, 255, 0.3)' },
              '&:hover fieldset': { borderColor: 'rgba(255, 255, 255, 0.5)' },
              '&.Mui-focused fieldset': { borderColor: 'rgba(255, 255, 255, 0.7)' },
            },
            '& .MuiInputBase-input': { color: 'white' },
            '& .MuiInputBase-input::placeholder': { color: 'rgba(255, 255, 255, 0.7)', opacity: 1 },
          }}
          slotProps={{
            ...params.slotProps,
            input: {
              ...params.slotProps.input,
              startAdornment: (
                <InputAdornment position="start">
                  <IconButton
                    size="small"
                    aria-label={t('search.submit')}
                    onClick={() => term && open(searchPath(term))}
                    sx={iconButtonSx}
                  >
                    <SearchIcon />
                  </IconButton>
                </InputAdornment>
              ),
              endAdornment: query ? (
                <InputAdornment position="end">
                  <IconButton size="small" aria-label={t('search.clear')} onClick={() => setQuery('')} sx={iconButtonSx}>
                    <ClearIcon fontSize="small" />
                  </IconButton>
                </InputAdornment>
              ) : null,
            },
          }}
        />
      )}
    />
  );
}
