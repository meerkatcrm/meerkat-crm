import { useEffect, useState } from 'react';
import { search, SearchParams, SearchResults } from '../api/search';
import { handleFetchError } from '../utils/errorHandler';

export const MIN_SEARCH_CHARS = 2;

/**
 * The global search results for a term, or null while it is shorter than
 * MIN_SEARCH_CHARS. The results of the previous term stay until the new ones arrive.
 */
export function useSearch(term: string, { type, limit, page }: SearchParams = {}) {
  const [data, setData] = useState<SearchResults | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const query = term.trim();
  const active = query.length >= MIN_SEARCH_CHARS;

  useEffect(() => {
    if (!active) {
      setData(null);
      setError(null);
      setLoading(false);
      return;
    }
    // A slower response for an earlier query must not replace a newer one.
    let cancelled = false;
    setLoading(true);
    search(query, { type, limit, page })
      .then((results) => {
        if (cancelled) return;
        setData(results);
        setError(null);
      })
      .catch((err) => {
        if (cancelled) return;
        setData(null);
        setError(handleFetchError(err, 'searching'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [active, query, type, limit, page, attempt]);

  return { data, loading, error, refetch: () => setAttempt((n) => n + 1) };
}
