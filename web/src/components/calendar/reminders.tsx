import { useEffect, useRef } from 'react';
import { BellRing } from 'lucide-react';
import { toast } from 'sonner';
import { CALENDAR_CHANGED, listCalendars, listEvents, type EventOccurrence } from '@/lib/calendar';
import { DAY_MS, formatDayLabel, formatTime, occurrenceKey, occurrenceStart } from '@/lib/calendar-dates';
import { readTimeFormat } from '@/lib/calendar-preferences';
import { useWorkspace } from '@/lib/workspace';

const POLL_MS = 5 * 60 * 1000;
/** Reminders missed by more than this, say while the computer slept, are stale news. */
const GRACE_MS = 10 * 60 * 1000;
/** Covers the longest lead time the editor offers, which is one week. */
const LOOKAHEAD_MS = 8 * DAY_MS;
const SHOWN_KEY = 'folio.v2.calendar-reminders';

/** Records a reminder as shown. Returns false if it already was, possibly by another tab. */
function claim(key: string): boolean {
  try {
    const now = Date.now();
    const shown = JSON.parse(localStorage.getItem(SHOWN_KEY) ?? '{}') as Record<string, number>;
    if (shown[key]) return false;
    const recent = Object.entries(shown).filter(([, when]) => now - when < DAY_MS);
    localStorage.setItem(SHOWN_KEY, JSON.stringify({ ...Object.fromEntries(recent), [key]: now }));
  } catch {
    // Without storage a reminder may repeat after a reload, which beats losing it.
  }
  return true;
}

/** Shows reminders for the user's own calendars anywhere in the app. */
export function CalendarReminders() {
  const { admin, go } = useWorkspace();
  const show = useRef<(occurrence: EventOccurrence) => void>(() => undefined);
  show.current = (occurrence) => {
    const start = occurrenceStart(occurrence);
    const when = occurrence.all_day
      ? formatDayLabel(start)
      : `${formatDayLabel(start)}, ${formatTime(start, readTimeFormat())}`;
    toast(occurrence.title, {
      id: `reminder-${occurrenceKey(occurrence)}`,
      icon: <BellRing size={17} />,
      description: [when, occurrence.location].filter(Boolean).join(' · '),
      // Out of the way of dialog buttons and the calendar's own messages.
      position: 'top-right',
      duration: 30000,
      action: { label: 'Open calendar', onClick: () => go('calendar') },
    });
  };

  useEffect(() => {
    if (!admin.calendar) return;
    let active = true;
    let timers: number[] = [];

    async function schedule() {
      try {
        const now = Date.now();
        const owned = (await listCalendars()).filter((calendar) => calendar.is_owner && !calendar.hidden);
        const items = owned.length
          ? await listEvents(
              new Date(now - GRACE_MS).toISOString(),
              new Date(now + LOOKAHEAD_MS).toISOString(),
              owned.map((calendar) => calendar.id),
            )
          : [];
        if (!active) return;
        timers.forEach(window.clearTimeout);
        timers = [];
        for (const occurrence of items) {
          if (occurrence.status === 'CANCELLED') continue;
          for (const { minutes_before } of occurrence.reminders) {
            const at = occurrenceStart(occurrence).getTime() - minutes_before * 60000;
            if (at < now - GRACE_MS || at > now + POLL_MS + 30000) continue;
            timers.push(
              window.setTimeout(
                () => {
                  if (claim(`${occurrenceKey(occurrence)}@${at}`)) show.current(occurrence);
                },
                Math.max(0, at - Date.now()),
              ),
            );
          }
        }
      } catch {
        // Offline or signed out; the next poll tries again.
      }
    }

    void schedule();
    const poll = window.setInterval(schedule, POLL_MS);
    window.addEventListener(CALENDAR_CHANGED, schedule);
    return () => {
      active = false;
      window.clearInterval(poll);
      timers.forEach(window.clearTimeout);
      window.removeEventListener(CALENDAR_CHANGED, schedule);
    };
  }, [admin.calendar]);

  return null;
}
