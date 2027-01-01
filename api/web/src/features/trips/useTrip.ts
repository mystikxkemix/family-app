import { useEffect } from 'react';
import { ApiError, tripsApi } from '../../lib/api';
import { navigate, useLoader } from '../../lib/hooks';
import type { TripDetail } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';

/**
 * Sends one change of a trip. `optimistic` shows the result at once; the
 * answer of the server (the whole trip) then replaces it. Returns false when
 * it failed (the error is shown).
 */
export type TripSend = (
  method: 'POST' | 'PATCH' | 'PUT' | 'DELETE',
  path: string,
  body?: unknown,
  optimistic?: (detail: TripDetail) => TripDetail,
  /** Called with the answer, to read what was created. */
  onAnswer?: (detail: TripDetail) => void,
) => Promise<boolean>;

export function useTrip(tripId: string) {
  const { run } = useFeedback();
  const loader = useLoader(() => tripsApi.get(tripId), [tripId]);
  const { setData, reload, error } = loader;

  // The trip was deleted (here or by someone else): back to all trips.
  useEffect(() => {
    if (error instanceof ApiError && error.status === 404) navigate('/trips', { replace: true });
  }, [error]);

  const send: TripSend = async (method, path, body, optimistic, onAnswer) => {
    if (optimistic) setData((current) => current && optimistic(current));
    const ok = await run(async () => {
      const answer = await tripsApi.send(method, tripId, path, body);
      setData(answer);
      onAnswer?.(answer);
    });
    if (!ok && optimistic) void reload();
    return ok;
  };

  return { ...loader, send };
}
