import { useCallback, useMemo, useSyncExternalStore } from 'react';

export function useMediaQuery(query: string) {
  const media = useMemo(() => window.matchMedia(query), [query]);
  const subscribe = useCallback(
    (change: () => void) => {
      media.addEventListener('change', change);
      return () => media.removeEventListener('change', change);
    },
    [media],
  );
  return useSyncExternalStore(subscribe, () => media.matches);
}
