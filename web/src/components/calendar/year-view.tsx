import { useMemo } from 'react';
import type { EventOccurrence } from '@/lib/calendar';
import {
  dayKey,
  groupByDay,
  isSameDay,
  monthGrid,
  weekdayLabels,
  type DateRange,
  type WeekStart,
} from '@/lib/calendar-dates';
import { cn } from '@/utils/cn';

export function YearView({
  range,
  events,
  weekStart,
  onOpenDay,
  onOpenMonth,
}: {
  range: DateRange;
  events: EventOccurrence[];
  weekStart: WeekStart;
  onOpenDay: (day: Date) => void;
  onOpenMonth: (month: Date) => void;
}) {
  const byDay = useMemo(() => groupByDay(events, range), [events, range]);
  const today = new Date();
  const year = range.start.getFullYear();
  const weekdays = weekdayLabels(weekStart, 'narrow');
  return (
    <div className="year-view">
      {Array.from({ length: 12 }, (_, index) => {
        const month = new Date(year, index, 1);
        return (
          <section key={index}>
            <button
              type="button"
              className={cn('year-month', month.getMonth() === today.getMonth() && year === today.getFullYear() && 'today')}
              onClick={() => onOpenMonth(month)}
            >
              {month.toLocaleDateString(undefined, { month: 'long' })}
            </button>
            <div className="year-grid">
              {weekdays.map((label, column) => (
                <span key={column} className="month-picker-weekday" aria-hidden="true">
                  {label}
                </span>
              ))}
              {monthGrid(month, weekStart).map((day) => {
                if (day.getMonth() !== index) return <span key={dayKey(day)} />;
                const count = byDay.get(dayKey(day))?.length ?? 0;
                const label = `${day.toLocaleDateString(undefined, { month: 'long', day: 'numeric' })}: ${count || 'no'} event${count === 1 ? '' : 's'}`;
                return (
                  <button
                    key={dayKey(day)}
                    type="button"
                    // Month names are the keyboard route; 365 tab stops would bury the rest of the page.
                    tabIndex={-1}
                    className={cn('year-day', isSameDay(day, today) && 'today')}
                    data-load={Math.min(count, 4)}
                    title={label}
                    aria-label={label}
                    onClick={() => onOpenDay(day)}
                  >
                    {day.getDate()}
                  </button>
                );
              })}
            </div>
          </section>
        );
      })}
    </div>
  );
}
