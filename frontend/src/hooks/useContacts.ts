// Custom hook for fetching and managing contacts
import { useState, useEffect, useCallback, useRef } from 'react';
import { isAuthenticated } from '../auth';
import {
  getContacts,
  GetContactsParams,
  ContactsResponse,
  Contact
} from '../api/contacts';
import { handleFetchError } from '../utils/errorHandler';

interface UseContactsResult {
  contacts: Contact[];
  total: number;
  page: number;
  loading: boolean;
  // The contacts and total answer the current params
  settled: boolean;
  error: string | null;
  refetch: () => Promise<void>;
}

export function useContacts(params: GetContactsParams = {}): UseContactsResult {
  // Destructure params to use primitive values as dependencies
  // This prevents re-fetches when callers pass new object references with identical values
  const { page: paramPage, limit, search, circles, circleMatch, sort, order, includeArchived, archived } = params;
  // An array is a new reference on every render, so depend on its content
  const circleKey = circles?.join('\u0000');
  const paramsKey = JSON.stringify([paramPage, limit, search, circleKey, circleMatch, sort, order, includeArchived, archived]);
  // The params the held contacts and total were fetched with
  const [dataKey, setDataKey] = useState<string | null>(null);

  const [contacts, setContacts] = useState<Contact[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(paramPage || 1);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // Only the newest request may update state; a slower older one is ignored.
  const latestRequest = useRef(0);

  const fetchContacts = useCallback(async () => {
    const requestId = ++latestRequest.current;
    setLoading(true);
    setError(null);

    try {
      if (!isAuthenticated()) {
        throw new Error('No authentication token found');
      }

      const fetchParams: GetContactsParams = {
        page: paramPage,
        limit,
        search,
        circles: circleKey ? circleKey.split('\u0000') : undefined,
        circleMatch,
        sort,
        order,
        includeArchived,
        archived,
      };
      const data: ContactsResponse = await getContacts(fetchParams);
      if (requestId !== latestRequest.current) return;
      setContacts(data.contacts || []);
      setTotal(data.total || 0);
      setPage(data.page || 1);
      setDataKey(paramsKey);
    } catch (err) {
      const message = handleFetchError(err, 'fetching contacts');
      if (requestId === latestRequest.current) setError(message);
    } finally {
      if (requestId === latestRequest.current) setLoading(false);
    }
  }, [paramsKey, paramPage, limit, search, circleKey, circleMatch, sort, order, includeArchived, archived]);

  useEffect(() => {
    fetchContacts();
  }, [fetchContacts]);

  return {
    contacts,
    total,
    page,
    loading,
    // loading is still false in the first render after the params change
    settled: !loading && !error && dataKey === paramsKey,
    error,
    refetch: fetchContacts,
  };
}
