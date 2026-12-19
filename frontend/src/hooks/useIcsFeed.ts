// Custom hook for the state of the user's calendar feed
import { useState, useEffect, useCallback } from 'react';
import { getIcsFeed, IcsFeed } from '../api/icsFeed';
import { handleFetchError } from '../utils/errorHandler';

interface UseIcsFeedResult {
  // null until the feed has been loaded once
  data: IcsFeed | null;
  loading: boolean;
  error: string | null;
  refetch: () => Promise<void>;
}

export function useIcsFeed(): UseIcsFeedResult {
  const [data, setData] = useState<IcsFeed | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const fetchFeed = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setData(await getIcsFeed());
    } catch (err) {
      setError(handleFetchError(err, 'fetching the calendar feed'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchFeed();
  }, [fetchFeed]);

  return { data, loading, error, refetch: fetchFeed };
}
