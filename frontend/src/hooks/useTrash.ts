// Custom hook for fetching the contacts in the trash
import { useState, useEffect, useCallback, useRef } from 'react';
import { getTrash, Trash } from '../api/trash';
import { handleFetchError } from '../utils/errorHandler';

interface UseTrashResult {
  data: Trash;
  loading: boolean;
  error: string | null;
  refetch: () => Promise<void>;
}

export function useTrash(): UseTrashResult {
  const [data, setData] = useState<Trash>({ contacts: [], retention_days: 0 });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const requestRef = useRef(0);

  const fetchTrash = useCallback(async () => {
    const requestId = requestRef.current + 1;
    requestRef.current = requestId;
    setLoading(true);
    setError(null);

    try {
      const trash = await getTrash();
      if (requestRef.current === requestId) {
        setData(trash);
      }
    } catch (err) {
      if (requestRef.current === requestId) {
        setError(handleFetchError(err, 'fetching the trash'));
      }
    } finally {
      if (requestRef.current === requestId) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    fetchTrash();
  }, [fetchTrash]);

  return { data, loading, error, refetch: fetchTrash };
}
