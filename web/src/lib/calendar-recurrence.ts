import { dayKey, fromKeys, wallTimeInZone, zonedTimeToDate } from './calendar-dates';

export type Frequency = 'DAILY' | 'WEEKLY' | 'MONTHLY' | 'YEARLY';

export interface Recurrence {
  freq: Frequency;
  interval: number;
  /** Two-letter weekdays; monthly rules carry a position, such as "4WE" or "-1FR". */
  byDay: string[];
  ends: 'never' | 'until' | 'count';
  until: string;
  count: number;
}

export const WEEKDAY_CODES = ['SU', 'MO', 'TU', 'WE', 'TH', 'FR', 'SA'];
const WORKDAYS = ['MO', 'TU', 'WE', 'TH', 'FR'];
const UNITS: Record<Frequency, string> = { DAILY: 'day', WEEKLY: 'week', MONTHLY: 'month', YEARLY: 'year' };
const POSITIONS: Record<string, string> = {
  '1': 'first',
  '2': 'second',
  '3': 'third',
  '4': 'fourth',
  '5': 'fifth',
  '-1': 'last',
};

export function newRecurrence(freq: Frequency, byDay: string[] = []): Recurrence {
  return { freq, interval: 1, byDay, ends: 'never', until: '', count: 10 };
}

export function weekdayCode(day: string): string {
  return WEEKDAY_CODES[fromKeys(day).getDay()];
}

export function weekdayName(code: string, style: 'short' | 'long' = 'long'): string {
  // 2 January 2000 was a Sunday.
  return new Date(2000, 0, 2 + WEEKDAY_CODES.indexOf(code)).toLocaleDateString(undefined, { weekday: style });
}

/** "4WE" for the fourth Wednesday; the fifth one becomes "-1WE", since not every month has five. */
export function monthlyPosition(day: string): string {
  const position = Math.ceil(fromKeys(day).getDate() / 7);
  return `${position === 5 ? -1 : position}${weekdayCode(day)}`;
}

/** Returns null for rules the form cannot represent, so they are kept as they are. */
export function parseRecurrence(rrule: string, startDay: string, timezone: string): Recurrence | null {
  const parts = new Map(
    rrule
      .replace(/^RRULE:/i, '')
      .toUpperCase()
      .split(';')
      .filter(Boolean)
      .map((part) => part.split('=') as [string, string]),
  );
  const freq = parts.get('FREQ') as Frequency;
  if (!UNITS[freq]) return null;
  const byDay = (parts.get('BYDAY') ?? '').split(',').filter(Boolean);
  for (const [key, value] of parts) {
    if (['FREQ', 'INTERVAL', 'UNTIL', 'COUNT', 'WKST'].includes(key)) continue;
    if (key === 'BYDAY') {
      const plain = byDay.every((code) => WEEKDAY_CODES.includes(code));
      if (freq === 'WEEKLY' && plain) continue;
      if (freq === 'MONTHLY' && byDay.length === 1 && byDay[0] === monthlyPosition(startDay)) continue;
    }
    // These only restate the start date, which is what the rule does by default.
    const start = fromKeys(startDay);
    if (key === 'BYMONTHDAY' && freq !== 'WEEKLY' && freq !== 'DAILY' && value === String(start.getDate())) continue;
    if (key === 'BYMONTH' && freq === 'YEARLY' && value === String(start.getMonth() + 1)) continue;
    return null;
  }
  let until = '';
  const rawUntil = parts.get('UNTIL') ?? '';
  if (rawUntil.length >= 8) {
    until = `${rawUntil.slice(0, 4)}-${rawUntil.slice(4, 6)}-${rawUntil.slice(6, 8)}`;
    if (rawUntil.endsWith('Z')) {
      const time = `${rawUntil.slice(9, 11)}:${rawUntil.slice(11, 13)}`;
      until = wallTimeInZone(new Date(`${until}T${time}:00Z`), timezone).slice(0, 10);
    }
  }
  const count = Number(parts.get('COUNT')) || 0;
  return {
    freq,
    interval: Number(parts.get('INTERVAL')) || 1,
    byDay,
    ends: until ? 'until' : count ? 'count' : 'never',
    until,
    count: count || 10,
  };
}

export function buildRecurrence(rule: Recurrence | null, allDay: boolean, timezone: string): string {
  if (!rule) return '';
  const parts = [`FREQ=${rule.freq}`];
  if (rule.interval > 1) parts.push(`INTERVAL=${rule.interval}`);
  if (rule.byDay.length && (rule.freq === 'WEEKLY' || rule.freq === 'MONTHLY')) parts.push(`BYDAY=${rule.byDay.join(',')}`);
  if (rule.ends === 'count') parts.push(`COUNT=${Math.max(1, rule.count)}`);
  if (rule.ends === 'until' && rule.until) {
    // A bare date means midnight, which would drop a timed event on the last day itself.
    const until = allDay
      ? rule.until.replace(/-/g, '')
      : `${zonedTimeToDate(`${rule.until}T23:59`, timezone).toISOString().slice(0, 16).replace(/[-:]/g, '')}59Z`;
    parts.push(`UNTIL=${until}`);
  }
  return parts.join(';');
}

/** Keeps a rule that follows the start date in step when that date moves. */
export function followStartDate(rule: Recurrence, from: string, to: string): Recurrence {
  if (rule.freq === 'WEEKLY' && rule.byDay.length === 1 && rule.byDay[0] === weekdayCode(from))
    return { ...rule, byDay: [weekdayCode(to)] };
  if (rule.freq === 'MONTHLY' && rule.byDay.length) return { ...rule, byDay: [monthlyPosition(to)] };
  return rule;
}

export function describePosition(code: string): string {
  const match = code.match(/^([+-]?\d+)([A-Z]{2})$/);
  if (!match) return code;
  return `${POSITIONS[String(Number(match[1]))] ?? match[1]} ${weekdayName(match[2])}`;
}

export function describeRecurrence(rrule: string, startDay: string, timezone: string): string {
  const rule = parseRecurrence(rrule, startDay, timezone);
  if (!rule) return 'Repeats on a custom schedule';
  const unit = UNITS[rule.freq];
  let text = rule.interval === 1 ? `Every ${unit}` : `Every ${rule.interval} ${unit}s`;
  if (rule.freq === 'WEEKLY' && rule.byDay.length) {
    if (rule.interval === 1 && isWorkweek(rule.byDay)) text = 'Every weekday';
    else {
      const sorted = [...rule.byDay].sort(
        (a, b) => ((WEEKDAY_CODES.indexOf(a) + 6) % 7) - ((WEEKDAY_CODES.indexOf(b) + 6) % 7),
      );
      text += ` on ${sorted.map((code) => weekdayName(code, sorted.length > 2 ? 'short' : 'long')).join(', ')}`;
    }
  }
  if (rule.freq === 'MONTHLY')
    text += rule.byDay.length ? ` on the ${describePosition(rule.byDay[0])}` : ` on day ${fromKeys(startDay).getDate()}`;
  if (rule.freq === 'YEARLY')
    text += ` on ${fromKeys(startDay).toLocaleDateString(undefined, { month: 'long', day: 'numeric' })}`;
  if (rule.ends === 'until')
    text += `, until ${fromKeys(rule.until).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })}`;
  if (rule.ends === 'count') text += `, ${rule.count} time${rule.count === 1 ? '' : 's'}`;
  return text;
}

export function isWorkweek(byDay: string[]): boolean {
  return byDay.length === 5 && WORKDAYS.every((code) => byDay.includes(code));
}

export function recurrencePresets(startDay: string): { id: string; label: string; rule: Recurrence | null }[] {
  const start = fromKeys(startDay);
  const code = weekdayCode(startDay);
  const position = monthlyPosition(startDay);
  return [
    { id: 'none', label: 'Does not repeat', rule: null },
    { id: 'daily', label: 'Every day', rule: newRecurrence('DAILY') },
    { id: 'workdays', label: 'Every weekday', rule: newRecurrence('WEEKLY', WORKDAYS) },
    { id: 'weekly', label: `Every week on ${weekdayName(code)}`, rule: newRecurrence('WEEKLY', [code]) },
    { id: 'monthly', label: `Every month on day ${start.getDate()}`, rule: newRecurrence('MONTHLY') },
    {
      id: 'position',
      label: `Every month on the ${describePosition(position)}`,
      rule: newRecurrence('MONTHLY', [position]),
    },
    {
      id: 'yearly',
      label: `Every year on ${start.toLocaleDateString(undefined, { month: 'long', day: 'numeric' })}`,
      rule: newRecurrence('YEARLY'),
    },
  ];
}

export function matchPreset(rule: Recurrence | null, startDay: string): string {
  if (!rule) return 'none';
  if (rule.interval !== 1 || rule.ends !== 'never') return 'custom';
  if (rule.freq === 'WEEKLY' && isWorkweek(rule.byDay)) return 'workdays';
  // A weekly rule without days repeats on the start day.
  const byDay = rule.freq === 'WEEKLY' && !rule.byDay.length ? [weekdayCode(startDay)] : rule.byDay;
  const preset = recurrencePresets(startDay).find(
    (entry) => entry.rule?.freq === rule.freq && entry.rule.byDay.join() === byDay.join(),
  );
  return preset?.id ?? 'custom';
}

export function defaultUntil(startDay: string, freq: Frequency): string {
  const start = fromKeys(startDay);
  if (freq === 'YEARLY') return dayKey(new Date(start.getFullYear() + 5, start.getMonth(), start.getDate()));
  return dayKey(new Date(start.getFullYear(), start.getMonth() + (freq === 'MONTHLY' ? 12 : 3), start.getDate()));
}
