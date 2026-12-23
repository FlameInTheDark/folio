import { useEffect, useMemo, useRef, type KeyboardEvent } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import {
  addDays,
  addMonths,
  dayKey,
  fromKeys,
  isSameDay,
  monthGrid,
  weekNumber,
  weekdayLabels,
  type DateRange,
  type WeekStart,
} from '@/lib/calendar-dates';
import { cn } from '@/utils/cn';

const ARROWS: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };

export function MonthPicker({
  month,
  onMonthChange,
  selected,
  range,
  weekStart,
  weekNumbers = false,
  markers,
  onSelect,
  hideHeader = false,
  className,
}: {
  month: Date;
  onMonthChange: (month: Date) => void;
  selected?: Date;
  /** Shades a span of days, such as the week currently on screen. */
  range?: DateRange;
  weekStart: WeekStart;
  weekNumbers?: boolean;
  /** Calendar colors to show as dots, keyed by day. */
  markers?: Map<string, string[]>;
  onSelect: (day: Date) => void;
  hideHeader?: boolean;
  className?: string;
}) {
  const grid = useRef<HTMLDivElement>(null);
  const pendingFocus = useRef<string | null>(null);
  const days = useMemo(() => monthGrid(month, weekStart), [month, weekStart]);
  const today = new Date();
  const inMonth = (day: Date) => day.getMonth() === month.getMonth();
  // Only one day is in the tab order; arrow keys reach the rest.
  const tabStop =
    selected && days.some((day) => isSameDay(day, selected))
      ? selected
      : (days.find((day) => inMonth(day) && isSameDay(day, today)) ?? days.find(inMonth)!);

  useEffect(() => {
    if (!pendingFocus.current) return;
    grid.current?.querySelector<HTMLButtonElement>(`[data-day="${pendingFocus.current}"]`)?.focus();
    pendingFocus.current = null;
  }, [month]);

  function handleKeys(event: KeyboardEvent) {
    const from = (event.target as HTMLElement).dataset.day;
    if (!from) return;
    let next: Date;
    if (event.key in ARROWS) next = addDays(fromKeys(from), ARROWS[event.key]);
    else if (event.key === 'PageUp') next = addMonths(fromKeys(from), -1);
    else if (event.key === 'PageDown') next = addMonths(fromKeys(from), 1);
    else return;
    event.preventDefault();
    event.stopPropagation();
    const button = grid.current?.querySelector<HTMLButtonElement>(`[data-day="${dayKey(next)}"]`);
    if (button && inMonth(next)) button.focus();
    else {
      pendingFocus.current = dayKey(next);
      onMonthChange(next);
    }
  }

  return (
    <div className={cn('month-picker', weekNumbers && 'with-weeks', className)}>
      {!hideHeader && (
        <div className="month-picker-header">
          <span aria-live="polite">{month.toLocaleDateString(undefined, { month: 'long', year: 'numeric' })}</span>
          <button
            type="button"
            className="icon-btn size-7"
            aria-label="Previous month"
            onClick={() => onMonthChange(addMonths(month, -1))}
          >
            <ChevronLeft size={16} />
          </button>
          <button
            type="button"
            className="icon-btn size-7"
            aria-label="Next month"
            onClick={() => onMonthChange(addMonths(month, 1))}
          >
            <ChevronRight size={16} />
          </button>
        </div>
      )}
      <div className="month-picker-grid" ref={grid} onKeyDown={handleKeys}>
        {weekNumbers && <span />}
        {weekdayLabels(weekStart, 'narrow').map((label, index) => (
          <span key={index} className="month-picker-weekday" aria-hidden="true">
            {label}
          </span>
        ))}
        {days.map((day, index) => {
          const key = dayKey(day);
          const colors = markers?.get(key) ?? [];
          const isToday = isSameDay(day, today);
          const isSelected = Boolean(selected && isSameDay(day, selected));
          return [
            weekNumbers && index % 7 === 0 ? (
              <span key={`w${key}`} className="month-picker-week" aria-hidden="true">
                {weekNumber(day, weekStart)}
              </span>
            ) : null,
            <button
              key={key}
              type="button"
              data-day={key}
              className={cn(
                'month-picker-day',
                !inMonth(day) && 'outside',
                range && day >= range.start && day < range.end && 'in-range',
                isToday && 'today',
                isSelected && 'selected',
              )}
              tabIndex={isSameDay(day, tabStop) ? 0 : -1}
              aria-label={`${day.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric', year: 'numeric' })}${colors.length ? ', has events' : ''}`}
              aria-current={isToday ? 'date' : undefined}
              aria-pressed={isSelected}
              onClick={() => onSelect(day)}
            >
              <span className="month-picker-number">{day.getDate()}</span>
              <span className="month-picker-dots" aria-hidden="true">
                {colors.slice(0, 3).map((color) => (
                  <i key={color} style={{ background: color }} />
                ))}
              </span>
            </button>,
          ];
        })}
      </div>
    </div>
  );
}
