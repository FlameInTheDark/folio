import { useMemo, type CSSProperties } from 'react';
import { CalendarPlus, MapPin, Repeat2, Video } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { meetingLink, type EventOccurrence } from '@/lib/calendar';
import {
  addDays,
  dayKey,
  daysBetween,
  formatDayLabel,
  formatDuration,
  formatTime,
  groupByDay,
  isSameDay,
  lastDayOf,
  occurrenceEnd,
  occurrenceKey,
  occurrenceStart,
  type DateRange,
  type TimeFormat,
} from '@/lib/calendar-dates';
import { cn } from '@/utils/cn';

function dayTime(occurrence: EventOccurrence, day: Date, format: TimeFormat): { time: string; detail: string } {
  const start = occurrenceStart(occurrence);
  const end = occurrenceEnd(occurrence);
  const length = daysBetween(start, lastDayOf(occurrence)) + 1;
  const position = length > 1 ? `Day ${daysBetween(start, day) + 1} of ${length}` : '';
  if (occurrence.all_day) return { time: 'All day', detail: position };
  if (length === 1)
    return {
      time: formatTime(start, format),
      detail: formatDuration(Math.round((end.getTime() - start.getTime()) / 60000)),
    };
  if (isSameDay(day, start)) return { time: formatTime(start, format), detail: position };
  if (isSameDay(day, lastDayOf(occurrence))) return { time: `Until ${formatTime(end, format)}`, detail: position };
  return { time: 'All day', detail: position };
}

export function AgendaRow({
  occurrence,
  day,
  timeFormat,
  dimPast,
  onOpen,
}: {
  occurrence: EventOccurrence;
  day: Date;
  timeFormat: TimeFormat;
  dimPast: boolean;
  onOpen: (occurrence: EventOccurrence, anchor: DOMRect) => void;
}) {
  const { time, detail } = dayTime(occurrence, day, timeFormat);
  const now = new Date();
  const running = !occurrence.all_day && occurrenceStart(occurrence) <= now && occurrenceEnd(occurrence) > now;
  return (
    <button
      type="button"
      className={cn(
        'agenda-row',
        dimPast && occurrenceEnd(occurrence) < now && 'event-past',
        occurrence.status === 'CANCELLED' && 'event-cancelled',
        occurrence.status === 'TENTATIVE' && 'event-tentative',
      )}
      data-event-key={occurrenceKey(occurrence)}
      style={{ '--event-color': occurrence.calendar_color } as CSSProperties}
      onClick={(event) => onOpen(occurrence, event.currentTarget.getBoundingClientRect())}
    >
      <span className="agenda-time">
        {time}
        {detail && <small>{detail}</small>}
      </span>
      <span className="agenda-bar" />
      <span className="min-w-0 flex-1">
        <span className="agenda-title">
          <span className="event-title">{occurrence.title}</span>
          {running && isSameDay(day, now) && <span className="agenda-now">Now</span>}
          {occurrence.recurring && <Repeat2 size={13} aria-label="Repeats" />}
        </span>
        <span className="agenda-meta">
          <span className="truncate">{occurrence.calendar_name}</span>
          {occurrence.location && (
            <span className="truncate">
              <MapPin size={12} />
              {occurrence.location}
            </span>
          )}
          {meetingLink(occurrence) && (
            <span>
              <Video size={12} />
              Video call
            </span>
          )}
        </span>
      </span>
    </button>
  );
}

export function AgendaView({
  range,
  events,
  timeFormat,
  dimPast,
  ready,
  onOpen,
  onCreate,
  onOpenDay,
}: {
  range: DateRange;
  events: EventOccurrence[];
  timeFormat: TimeFormat;
  dimPast: boolean;
  ready: boolean;
  onOpen: (occurrence: EventOccurrence, anchor: DOMRect) => void;
  onCreate: (day: Date) => void;
  onOpenDay: (day: Date) => void;
}) {
  const byDay = useMemo(() => groupByDay(events, range), [events, range]);
  const today = new Date();
  const days: Date[] = [];
  for (let day = range.start; day < range.end; day = addDays(day, 1)) {
    if (byDay.has(dayKey(day)) || isSameDay(day, today)) days.push(day);
  }

  if (ready && !byDay.size)
    return (
      <div className="calendar-empty">
        <CalendarPlus size={34} />
        <h3>Nothing planned</h3>
        <p>There are no events in this period.</p>
        <Button variant="outline" size="sm" onClick={() => onCreate(range.start)}>
          Add an event
        </Button>
      </div>
    );

  return (
    <div className="agenda">
      {days.map((day) => {
        const items = byDay.get(dayKey(day)) ?? [];
        const isToday = isSameDay(day, today);
        return (
          <section key={dayKey(day)} className={cn('agenda-day', isToday && 'today')}>
            <button type="button" className="agenda-date" onClick={() => onOpenDay(day)}>
              <strong>{day.getDate()}</strong>
              <span>
                <span>{day.toLocaleDateString(undefined, { weekday: 'long' })}</span>
                <small>
                  {Math.abs(daysBetween(today, day)) <= 1
                    ? formatDayLabel(day)
                    : day.toLocaleDateString(undefined, { month: 'long' })}
                </small>
              </span>
            </button>
            <div className="min-w-0">
              {items.map((occurrence) => (
                <AgendaRow
                  key={occurrenceKey(occurrence)}
                  occurrence={occurrence}
                  day={day}
                  timeFormat={timeFormat}
                  dimPast={dimPast}
                  onOpen={onOpen}
                />
              ))}
              {!items.length && ready && (
                <button type="button" className="agenda-free" onClick={() => onCreate(day)}>
                  Nothing planned today. Add an event
                </button>
              )}
            </div>
          </section>
        );
      })}
    </div>
  );
}
