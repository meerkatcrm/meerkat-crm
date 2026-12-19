import { Link as RouterLink, useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Alert, Box, Button, CircularProgress, Link, Pagination, Stack, Typography } from '@mui/material';
import { SEARCH_GROUPS } from './api/search';
import { MIN_SEARCH_CHARS, useSearch } from './hooks/useSearch';
import { hitPath, hitsOf, SearchHitText, searchPath } from './components/SearchHit';

// Results per group on the page of all groups, and on the page of one group
const OVERVIEW_LIMIT = 10;
const PAGE_SIZE = 25;

/** Every result of the global search: the first of each group, or one group page by page (?tab=). */
export default function SearchPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const term = (params.get('q') ?? '').trim();
  const tab = SEARCH_GROUPS.find((group) => group === params.get('tab'));
  const page = Math.max(1, parseInt(params.get('page') ?? '', 10) || 1);
  const { data, loading, error, refetch } = useSearch(
    term,
    tab ? { type: tab, limit: PAGE_SIZE, page } : { limit: OVERVIEW_LIMIT }
  );
  const groups = SEARCH_GROUPS.filter((group) => (data?.[group]?.total ?? 0) > 0);

  return (
    <Box sx={{ maxWidth: 1200, mx: 'auto', mt: 2, p: 2 }}>
      <Typography variant="h5" component="h1" gutterBottom sx={{ overflowWrap: 'anywhere' }}>
        {t('search.resultsFor', { query: term })}
      </Typography>
      {tab && (
        <Button component={RouterLink} to={searchPath(term)} size="small" sx={{ mb: 1 }}>
          {t('search.allGroups')}
        </Button>
      )}
      {term.length < MIN_SEARCH_CHARS && <Typography sx={{ color: 'text.secondary' }}>{t('search.tooShort')}</Typography>}
      {error && (
        <Alert severity="error" action={<Button color="inherit" size="small" onClick={refetch}>{t('errorBoundary.tryAgain')}</Button>}>
          {error}
        </Alert>
      )}
      {loading && !data && (
        <Box sx={{ display: 'flex', justifyContent: 'center', mt: 4 }}>
          <CircularProgress aria-label={t('search.searching')} />
        </Box>
      )}
      {data && groups.length === 0 && (
        <Typography sx={{ color: 'text.secondary' }}>{t('search.noResults', { query: term })}</Typography>
      )}
      <Stack spacing={3} aria-busy={loading}>
        {data &&
          groups.map((group) => {
            const total = data[group]?.total ?? 0;
            const hits = hitsOf(data, group);
            return (
              <Box key={group} component="section" aria-labelledby={`search-${group}`}>
                <Typography variant="h6" component="h2" id={`search-${group}`}>
                  {t(`search.${group}`)} ({total})
                </Typography>
                <Box component="ul" sx={{ listStyle: 'none', m: 0, p: 0 }}>
                  {hits.map((hit) => (
                    <Box component="li" key={hit.item.id} sx={{ py: 1 }}>
                      <Link component={RouterLink} to={hitPath(hit, term)} underline="hover" color="inherit">
                        <SearchHitText hit={hit} />
                      </Link>
                    </Box>
                  ))}
                </Box>
                {!tab && total > hits.length && (
                  <Button component={RouterLink} to={searchPath(term, group)} size="small">
                    {t('search.showAllCount', { count: total })}
                  </Button>
                )}
                {tab === 'contacts' && (
                  <Button component={RouterLink} to={`/contacts?search=${encodeURIComponent(term)}`} size="small">
                    {t('search.showInContactList')}
                  </Button>
                )}
                {tab && total > PAGE_SIZE && (
                  <Stack sx={{ alignItems: 'center', mt: 2 }}>
                    <Pagination
                      count={Math.ceil(total / PAGE_SIZE)}
                      page={page}
                      onChange={(_, next) => navigate(searchPath(term, tab, next))}
                    />
                  </Stack>
                )}
              </Box>
            );
          })}
      </Stack>
    </Box>
  );
}
