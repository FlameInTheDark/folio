import { localTimezone, parseEventDate, type EventOccurrence } from './calendar';

export type CalendarView = 'month' | 'week' | 'day' | 'agenda' | 'year';
export type WeekStart = 0 | 1 | 6;
export type TimeFormat = 'auto' | '12' | '24';
export interface DateRange {
  start: Date;
  end: Date;
}

export const DAY_MS = 24 * 60 * 60 * 1000;

function pad(value: number) {
  return String(value).padStart(2, '0');
}

export function dayKey(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

export function timeKey(date: Date): string {
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function fromKeys(day: string, time = '00:00'): Date {
  const [year, month, date] = day.split('-').map(Number);
  const [hours, minutes] = time.split(':').map(Number);
  return new Date(year, month - 1, date, hours, minutes);
}

export function startOfDay(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate());
}

export function addDays(date: Date, days: number): Date {
  const next = new Date(date);
  next.setDate(next.getDate() + days);
  return next;
}

export function addMonths(date: Date, months: number): Date {
  const lastDay = new Date(date.getFullYear(), date.getMonth() + months + 1, 0).getDate();
  return new Date(date.getFullYear(), date.getMonth() + months, Math.min(date.getDate(), lastDay));
}

export function startOfMonth(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), 1);
}

export function startOfWeek(date: Date, weekStart: WeekStart): Date {
  return addDays(startOfDay(date), -((date.getDay() - weekStart + 7) % 7));
}

export function isSameDay(a: Date, b: Date): boolean {
  return dayKey(a) === dayKey(b);
}

/** Whole calendar days between two dates, unaffected by daylight saving changes. */
export function daysBetween(start: Date, end: Date): number {
  return Math.round((startOfDay(end).getTime() - startOfDay(start).getTime()) / DAY_MS);
}

export function monthGrid(month: Date, weekStart: WeekStart): Date[] {
  const first = startOfWeek(startOfMonth(month), weekStart);
  return Array.from({ length: 42 }, (_, index) => addDays(first, index));
}

export function weekdayLabels(weekStart: WeekStart, style: 'narrow' | 'short' | 'long' = 'short'): string[] {
  const first = startOfWeek(new Date(), weekStart);
  return Array.from({ length: 7 }, (_, index) =>
    addDays(first, index).toLocaleDateString(undefined, { weekday: style }),
  );
}

export function weekNumber(date: Date, weekStart: WeekStart): number {
  if (weekStart === 1) {
    const thursday = addDays(startOfWeek(date, 1), 3);
    const firstThursday = addDays(startOfWeek(new Date(thursday.getFullYear(), 0, 4), 1), 3);
    return 1 + Math.round(daysBetween(firstThursday, thursday) / 7);
  }
  const endOfWeek = addDays(startOfWeek(date, weekStart), 6);
  const firstWeek = startOfWeek(new Date(endOfWeek.getFullYear(), 0, 1), weekStart);
  return 1 + Math.round(daysBetween(firstWeek, startOfWeek(date, weekStart)) / 7);
}

export function viewRange(view: CalendarView, cursor: Date, weekStart: WeekStart): DateRange {
  switch (view) {
    case 'month': {
      const start = startOfWeek(startOfMonth(cursor), weekStart);
      return { start, end: addDays(start, 42) };
    }
    case 'week': {
      const start = startOfWeek(cursor, weekStart);
      return { start, end: addDays(start, 7) };
    }
    case 'day':
      return { start: startOfDay(cursor), end: addDays(startOfDay(cursor), 1) };
    case 'agenda':
      return { start: startOfDay(cursor), end: addMonths(cursor, 1) };
    case 'year':
      return { start: new Date(cursor.getFullYear(), 0, 1), end: new Date(cursor.getFullYear() + 1, 0, 1) };
  }
}

export function shiftCursor(view: CalendarView, cursor: Date, direction: 1 | -1): Date {
  switch (view) {
    case 'month':
      return addMonths(startOfMonth(cursor), direction);
    case 'week':
      return addDays(cursor, 7 * direction);
    case 'day':
      return addDays(cursor, direction);
    case 'agenda':
      return addMonths(cursor, direction);
    case 'year':
      return addMonths(cursor, 12 * direction);
  }
}

export function viewTitle(view: CalendarView, cursor: Date, weekStart: WeekStart): string {
  if (view === 'year') return String(cursor.getFullYear());
  if (view === 'month') return cursor.toLocaleDateString(undefined, { month: 'long', year: 'numeric' });
  if (view === 'day')
    return cursor.toLocaleDateString(undefined, { month: 'long', day: 'numeric', year: 'numeric' });
  const { start, end } = viewRange(view, cursor, weekStart);
  const last = addDays(end, -1);
  if (view === 'week' && start.getMonth() === last.getMonth())
    return start.toLocaleDateString(undefined, { month: 'long', year: 'numeric' });
  const from = start.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  const to = last.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
  return `${from} – ${to}`;
}

function timeOptions(format: TimeFormat): Intl.DateTimeFormatOptions {
  if (format === '12') return { hour12: true };
  if (format === '24') return { hourCycle: 'h23' };
  return {};
}

export function formatTime(date: Date, format: TimeFormat, timeZone?: string): string {
  return date.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit', ...timeOptions(format), timeZone });
}

/** A slot label: "9 AM" on a 12-hour clock, "09:00" on a 24-hour one. */
export function formatHour(hour: number, format: TimeFormat): string {
  const date = new Date(2000, 0, 1, hour);
  const twelveHour = new Intl.DateTimeFormat(undefined, { hour: 'numeric', ...timeOptions(format) }).resolvedOptions()
    .hour12;
  return date.toLocaleTimeString(undefined, {
    hour: twelveHour ? 'numeric' : '2-digit',
    minute: twelveHour ? undefined : '2-digit',
    ...timeOptions(format),
  });
}

export function formatDayLabel(date: Date): string {
  const offset = daysBetween(new Date(), date);
  if (offset === 0) return 'Today';
  if (offset === 1) return 'Tomorrow';
  if (offset === -1) return 'Yesterday';
  return date.toLocaleDateString(undefined, {
    weekday: 'short',
    month: 'short',
    day: 'numeric',
    year: date.getFullYear() === new Date().getFullYear() ? undefined : 'numeric',
  });
}

export function formatDuration(minutes: number): string {
  if (minutes < 60) return `${minutes} min`;
  const hours = minutes / 60;
  return `${Number.isInteger(hours) ? hours : hours.toFixed(2).replace(/0$/, '')} h`;
}

export function reminderLabel(minutes: number): string {
  if (minutes === 0) return 'At start time';
  const units: [number, string][] = [
    [10080, 'week'],
    [1440, 'day'],
    [60, 'hour'],
  ];
  for (const [size, unit] of units) {
    if (minutes % size === 0) return `${minutes / size} ${unit}${minutes === size ? '' : 's'} before`;
  }
  return `${minutes} minute${minutes === 1 ? '' : 's'} before`;
}

export function wallTimeInZone(date: Date, timeZone: string): string {
  try {
    const parts = new Intl.DateTimeFormat('en-CA', {
      timeZone: timeZone || localTimezone(),
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hourCycle: 'h23',
    }).formatToParts(date);
    const get = (type: string) => parts.find((part) => part.type === type)?.value ?? '';
    return `${get('year')}-${get('month')}-${get('day')}T${get('hour')}:${get('minute')}`;
  } catch {
    return `${dayKey(date)}T${timeKey(date)}`;
  }
}

/** Resolves a wall-clock time in a named zone to the moment it describes. */
export function zonedTimeToDate(local: string, timeZone: string): Date {
  const target = Date.parse(`${local.slice(0, 16)}:00Z`);
  let guess = target;
  // The offset depends on the result, so a second pass settles times near a clock change.
  for (let pass = 0; pass < 2; pass++) {
    guess += target - Date.parse(`${wallTimeInZone(new Date(guess), timeZone)}:00Z`);
  }
  return new Date(guess);
}

export function timezoneOffsetLabel(timeZone: string, at = new Date()): string {
  try {
    return (
      new Intl.DateTimeFormat('en-US', { timeZone, timeZoneName: 'shortOffset' })
        .formatToParts(at)
        .find((part) => part.type === 'timeZoneName')?.value ?? ''
    );
  } catch {
    return '';
  }
}

export function occurrenceKey(occurrence: EventOccurrence): string {
  return `${occurrence.id}::${occurrence.recurrence_id || 'master'}`;
}

export function occurrenceStart(occurrence: EventOccurrence): Date {
  return parseEventDate(occurrence.start, occurrence.all_day) ?? new Date(NaN);
}

export function occurrenceEnd(occurrence: EventOccurrence): Date {
  return parseEventDate(occurrence.end, occurrence.all_day) ?? occurrenceStart(occurrence);
}

/** The last day an event touches. Ends are exclusive, so midnight belongs to the previous day. */
export function lastDayOf(occurrence: EventOccurrence): Date {
  const start = occurrenceStart(occurrence);
  const end = occurrenceEnd(occurrence);
  return startOfDay(end > start ? new Date(end.getTime() - 1) : start);
}

export function groupByDay(occurrences: EventOccurrence[], range: DateRange): Map<string, EventOccurrence[]> {
  const days = new Map<string, EventOccurrence[]>();
  for (const occurrence of occurrences) {
    const start = startOfDay(occurrenceStart(occurrence));
    if (Number.isNaN(start.getTime())) continue;
    const last = lastDayOf(occurrence);
    for (let day = start < range.start ? range.start : start; day <= last && day < range.end; day = addDays(day, 1)) {
      const key = dayKey(day);
      const list = days.get(key);
      if (list) list.push(occurrence);
      else days.set(key, [occurrence]);
    }
  }
  for (const list of days.values())
    list.sort(
      (a, b) =>
        Number(b.all_day) - Number(a.all_day) ||
        occurrenceStart(a).getTime() - occurrenceStart(b).getTime() ||
        a.title.localeCompare(b.title),
    );
  return days;
}

/** For tight spaces: "9:30am", "3pm", or "09:30" on a 24-hour clock. */
export function formatShortTime(date: Date, format: TimeFormat): string {
  const text = formatTime(date, format);
  return /[ap]\.?m/i.test(text) ? text.replace(':00', '').replace(/[\s.]/g, '').toLowerCase() : text;
}

export function formatTimeRange(start: Date, end: Date, format: TimeFormat, timeZone?: string): string {
  return `${formatTime(start, format, timeZone)} – ${formatTime(end, format, timeZone)}`;
}

export function formatWhen(occurrence: EventOccurrence, format: TimeFormat): string {
  const start = occurrenceStart(occurrence);
  const end = occurrenceEnd(occurrence);
  const last = lastDayOf(occurrence);
  const long: Intl.DateTimeFormatOptions = {
    weekday: 'long',
    month: 'long',
    day: 'numeric',
    year: start.getFullYear() === new Date().getFullYear() ? undefined : 'numeric',
  };
  const short: Intl.DateTimeFormatOptions = { weekday: 'short', month: 'short', day: 'numeric' };
  if (isSameDay(start, last)) {
    const day = start.toLocaleDateString(undefined, long);
    return occurrence.all_day ? day : `${day}, ${formatTimeRange(start, end, format)}`;
  }
  const from = start.toLocaleDateString(undefined, short);
  const to = (occurrence.all_day ? last : end).toLocaleDateString(undefined, short);
  if (occurrence.all_day) return `${from} – ${to}`;
  return `${from}, ${formatTime(start, format)} – ${to}, ${formatTime(end, format)}`;
}

/** Shown when an event was planned in a zone whose clock differs from the viewer's. */
export function formatOriginalTime(occurrence: EventOccurrence, format: TimeFormat): string {
  if (occurrence.all_day || !occurrence.timezone) return '';
  const start = occurrenceStart(occurrence);
  const zone = occurrence.timezone;
  if (wallTimeInZone(start, zone) === wallTimeInZone(start, localTimezone())) return '';
  return `${formatTimeRange(start, occurrenceEnd(occurrence), format, zone)} in ${zone.split('/').pop()?.replace(/_/g, ' ')}`;
}
