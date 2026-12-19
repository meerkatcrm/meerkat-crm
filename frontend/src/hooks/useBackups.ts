// Custom hook for fetching the server backups
import { useState, useEffect, useCallback, useRef } from 'react';
import { getBackups, Backups } from '../api/backups';
import { handleFetchError } from '../utils/errorHandler';

interface UseBackupsResult {
  // null until the list has been loaded once
  data: Backups | null;
  loading: boolean;
  error: string | null;
  refetch: () => Promise<void>;
}

export function useBackups(): UseBackupsResult {
  const [data, setData] = useState<Backups | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const requestRef = useRef(0);

  const fetchBackups = useCallback(async () => {
    const requestId = requestRef.current + 1;
    requestRef.current = requestId;
    setLoading(true);
    setError(null);

    try {
      const backups = await getBackups();
      if (requestRef.current === requestId) {
        setData(backups);
      }
    } catch (err) {
      if (requestRef.current === requestId) {
        setError(handleFetchError(err, 'fetching the backups'));
      }
    } finally {
      if (requestRef.current === requestId) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    fetchBackups();
  }, [fetchBackups]);

  return { data, loading, error, refetch: fetchBackups };
}
