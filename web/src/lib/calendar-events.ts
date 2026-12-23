import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react';
import { toast } from 'sonner';
import { calendarApiError, listEvents, type EventOccurrence } from './calendar';
import type { DateRange } from './calendar-dates';

/**
 * Keeps every loaded range in memory so moving between periods is instant.
 * Cached ranges are shown first and refreshed in the background.
 */
export function useEventStore() {
  const cache = useRef(new Map<string, EventOccurrence[]>());
  const pending = useRef(new Map<string, Promise<void>>());
  const versionRef = useRef(0);
  const [version, setVersion] = useState(0);
  const [revision, bump] = useReducer((count: number) => count + 1, 0);

  const refresh = useCallback(() => {
    versionRef.current += 1;
    pending.current.clear();
    setVersion(versionRef.current);
  }, []);

  const mutate = useCallback((change: (items: EventOccurrence[]) => EventOccurrence[]) => {
    for (const [key, items] of cache.current) cache.current.set(key, change(items));
    bump();
  }, []);

  const load = useCallback((start: string, end: string): Promise<void> => {
    const key = `${start}|${end}`;
    const running = pending.current.get(key);
    if (running) return running;
    const startedAt = versionRef.current;
    const request: Promise<void> = listEvents(start, end, [])
      .then((items) => {
        // A change made while this was loading has already asked for newer data.
        if (startedAt !== versionRef.current) return;
        cache.current.set(key, items);
        bump();
      })
      .finally(() => {
        if (pending.current.get(key) === request) pending.current.delete(key);
      });
    pending.current.set(key, request);
    return request;
  }, []);

  const read = useCallback((key: string) => cache.current.get(key), []);

  return useMemo(() => ({ version, revision, refresh, mutate, load, read }), [version, revision, refresh, mutate, load, read]);
}

export type EventStore = ReturnType<typeof useEventStore>;

export function useEventRange(store: EventStore, range: DateRange, enabled: boolean) {
  const start = range.start.toISOString();
  const end = range.end.toISOString();
  const [loading, setLoading] = useState(false);
  const previous = useRef<EventOccurrence[]>([]);
  const { load, version } = store;

  useEffect(() => {
    if (!enabled) return;
    let active = true;
    setLoading(true);
    load(start, end)
      .catch((error) => {
        if (active) toast.error(calendarApiError(error, 'Could not load calendar events.'), { id: 'calendar-events' });
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [enabled, start, end, load, version]);

  const cached = store.read(`${start}|${end}`);
  // Hold the last period on screen until the next one arrives, rather than flashing empty.
  if (cached) previous.current = cached;
  return { events: cached ?? previous.current, loading, ready: Boolean(cached) };
}
