// Custom hook for fetching the circles with their colour, description and size
import { useState, useEffect, useCallback, useRef } from 'react';
import { Circle, getCircleDetails } from '../api/circles';
import { handleFetchError } from '../utils/errorHandler';

interface UseCirclesResult {
  data: Circle[];
  loading: boolean;
  error: string | null;
  refetch: () => Promise<void>;
}

export function useCircles(): UseCirclesResult {
  const [data, setData] = useState<Circle[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const requestRef = useRef(0);

  const fetchCircles = useCallback(async () => {
    const requestId = requestRef.current + 1;
    requestRef.current = requestId;
    setLoading(true);
    setError(null);

    try {
      const circles = await getCircleDetails();
      if (requestRef.current === requestId) {
        setData(circles);
      }
    } catch (err) {
      if (requestRef.current === requestId) {
        setError(handleFetchError(err, 'fetching circles'));
      }
    } finally {
      if (requestRef.current === requestId) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    fetchCircles();
  }, [fetchCircles]);

  return { data, loading, error, refetch: fetchCircles };
}

/** The colour of each circle that has one, by lower-case name: names match without regard to case. */
export function circleColors(circles: Circle[]): Map<string, string> {
  return new Map(circles.filter((c) => c.color).map((c) => [c.name.toLowerCase(), c.color]));
}
