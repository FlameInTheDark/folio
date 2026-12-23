import { useCallback } from 'react';
import type { CalendarView, TimeFormat, WeekStart } from './calendar-dates';
import { useStored } from './storage';

export interface CalendarPreferences {
  view: CalendarView;
  sidebar: boolean;
  weekStart: WeekStart;
  timeFormat: TimeFormat;
  weekends: boolean;
  weekNumbers: boolean;
  dimPast: boolean;
}

const defaults: CalendarPreferences = {
  view: 'month',
  sidebar: true,
  weekStart: 1,
  timeFormat: 'auto',
  weekends: true,
  weekNumbers: false,
  dimPast: true,
};

export function useCalendarPreferences() {
  const [stored, setStored] = useStored<Partial<CalendarPreferences>>('calendar', defaults);
  const update = useCallback(
    (patch: Partial<CalendarPreferences>) => setStored((current) => ({ ...current, ...patch })),
    [setStored],
  );
  return [{ ...defaults, ...stored } as CalendarPreferences, update] as const;
}

/** For code that runs outside the page and needs the setting as it is right now. */
export function readTimeFormat(): TimeFormat {
  try {
    const stored = JSON.parse(localStorage.getItem('folio.v2.calendar') ?? '{}') as Partial<CalendarPreferences>;
    return stored.timeFormat ?? defaults.timeFormat;
  } catch {
    return defaults.timeFormat;
  }
}
