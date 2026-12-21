// Custom hook for the user's connection to an Immich server
import { useState, useEffect, useCallback } from 'react';
import { getImmichConnection, ImmichConnection } from '../api/immich';
import { handleFetchError } from '../utils/errorHandler';

interface UseImmichConnectionResult {
  // null until the connection has been loaded once
  data: ImmichConnection | null;
  loading: boolean;
  error: string | null;
  refetch: () => Promise<void>;
}

export function useImmichConnection(): UseImmichConnectionResult {
  const [data, setData] = useState<ImmichConnection | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const fetchConnection = useCallback(async () => {
    setError(null);
    try {
      setData(await getImmichConnection());
    } catch (err) {
      setError(handleFetchError(err, 'fetching the Immich connection'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchConnection();
  }, [fetchConnection]);

  // A sync runs in the background on the server: poll until it is done.
  const syncRunning = data?.sync_running ?? false;
  // The next poll is set once the last one has answered, so slow answers do not pile up.
  useEffect(() => {
    if (!syncRunning) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      await fetchConnection();
      if (!stopped) timer = setTimeout(poll, 2000);
    };
    timer = setTimeout(poll, 2000);
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [syncRunning, fetchConnection]);

  return { data, loading, error, refetch: fetchConnection };
}
