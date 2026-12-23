import { useEffect, useMemo, useRef, useState } from 'react';
import { ChevronDown, Search } from 'lucide-react';
import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { allTimezones, localTimezone } from '@/lib/calendar';
import {
  dayKey,
  formatDuration,
  formatTime,
  fromKeys,
  timezoneOffsetLabel,
  type TimeFormat,
  type WeekStart,
} from '@/lib/calendar-dates';
import { cn } from '@/utils/cn';
import { MonthPicker } from './month-picker';

export function DateField({
  value,
  onChange,
  weekStart,
  label,
  invalid = false,
}: {
  value: string;
  onChange: (day: string) => void;
  weekStart: WeekStart;
  label: string;
  invalid?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [month, setMonth] = useState(() => fromKeys(value));
  const date = fromKeys(value);
  const text = date.toLocaleDateString(undefined, {
    weekday: 'short',
    month: 'short',
    day: 'numeric',
    year: date.getFullYear() === new Date().getFullYear() ? undefined : 'numeric',
  });
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (next) setMonth(date);
        setOpen(next);
      }}
    >
      <PopoverTrigger asChild>
        <button type="button" className="date-field" aria-label={`${label}: ${text}`} aria-invalid={invalid}>
          {text}
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-[268px] p-3">
        <MonthPicker
          month={month}
          onMonthChange={setMonth}
          selected={date}
          weekStart={weekStart}
          onSelect={(day) => {
            onChange(dayKey(day));
            setOpen(false);
          }}
        />
      </PopoverContent>
    </Popover>
  );
}

function toMinutes(time: string) {
  const [hours, minutes] = time.split(':').map(Number);
  return hours * 60 + minutes;
}

function toTime(minutes: number) {
  const wrapped = ((minutes % 1440) + 1440) % 1440;
  return `${String(Math.floor(wrapped / 60)).padStart(2, '0')}:${String(wrapped % 60).padStart(2, '0')}`;
}

/** Accepts what people type: "9", "930", "9:30", "9.30pm", "21:30". */
export function parseTime(text: string): string | null {
  const match = text
    .trim()
    .toLowerCase()
    .match(/^(\d{1,2})(?:[:.\s]?(\d{2}))?\s*([ap])?\.?m?\.?$/);
  if (!match) return null;
  let hours = Number(match[1]);
  const minutes = Number(match[2] ?? 0);
  if (match[3]) {
    if (hours < 1 || hours > 12) return null;
    hours = (hours % 12) + (match[3] === 'p' ? 12 : 0);
  }
  return hours < 24 && minutes < 60 ? toTime(hours * 60 + minutes) : null;
}

export function TimeField({
  value,
  onChange,
  format,
  label,
  from,
  invalid = false,
}: {
  value: string;
  onChange: (time: string) => void;
  format: TimeFormat;
  label: string;
  /** For an end time: options start here and show how long the event becomes. */
  from?: string;
  invalid?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<string | null>(null);
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const display = (time: string) => formatTime(fromKeys('2000-01-01', time), format);
  const options = useMemo(() => {
    if (!from) return Array.from({ length: 96 }, (_, index) => ({ time: toTime(index * 15), length: 0 }));
    return Array.from({ length: 48 }, (_, index) => {
      const length = index < 3 ? (index + 1) * 15 : (index - 1) * 30;
      return { time: toTime(toMinutes(from) + length), length };
    }).filter((option) => option.length < 1440);
  }, [from]);

  useEffect(() => {
    if (!open) return;
    const frame = requestAnimationFrame(() => {
      const box = list.current;
      const target =
        box?.querySelector<HTMLElement>('[aria-selected="true"]') ??
        (from ? null : box?.querySelector<HTMLElement>(`[data-time="${value.slice(0, 2)}:00"]`));
      if (box && target) box.scrollTop = target.offsetTop - box.clientHeight / 2 + target.offsetHeight / 2;
    });
    return () => cancelAnimationFrame(frame);
  }, [open, value, from]);

  function commit() {
    const parsed = draft === null ? null : parseTime(draft);
    setDraft(null);
    if (parsed && parsed !== value) onChange(parsed);
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverAnchor asChild>
        <input
          ref={field}
          className="date-field time-field"
          aria-label={label}
          aria-invalid={invalid}
          autoComplete="off"
          value={draft ?? display(value)}
          onChange={(event) => setDraft(event.target.value)}
          onFocus={(event) => event.target.select()}
          onClick={() => setOpen(true)}
          onBlur={commit}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && !event.ctrlKey && !event.metaKey) {
              event.preventDefault();
              commit();
              setOpen(false);
            } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
              event.preventDefault();
              const step = event.key === 'ArrowDown' ? 15 : -15;
              setDraft(null);
              onChange(toTime(Math.floor(toMinutes(value) / 15) * 15 + step));
            } else if (event.key === 'Tab') setOpen(false);
          }}
        />
      </PopoverAnchor>
      <PopoverContent
        align="start"
        className="w-auto min-w-[8.5rem] p-1"
        onOpenAutoFocus={(event) => event.preventDefault()}
        onCloseAutoFocus={(event) => event.preventDefault()}
        onInteractOutside={(event) => {
          if (event.target === field.current) event.preventDefault();
        }}
      >
        {/* A modal dialog blocks wheel events that bubble out of it, so stop them here. */}
        <div
          ref={list}
          className="time-options"
          role="listbox"
          aria-label={label}
          onWheel={(event) => event.stopPropagation()}
          onTouchMove={(event) => event.stopPropagation()}
        >
          {options.map((option) => (
            <button
              key={option.length || option.time}
              type="button"
              role="option"
              tabIndex={-1}
              data-time={option.time}
              aria-selected={option.time === value}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => {
                setDraft(null);
                onChange(option.time);
                setOpen(false);
              }}
            >
              {display(option.time)}
              {option.length > 0 && <small>{formatDuration(option.length)}</small>}
            </button>
          ))}
        </div>
      </PopoverContent>
    </Popover>
  );
}

export function TimezoneField({
  value,
  onChange,
  className,
}: {
  value: string;
  onChange: (timezone: string) => void;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const zones = useMemo(() => {
    const all = allTimezones();
    return all.includes('UTC') ? all : ['UTC', ...all];
  }, []);
  const needle = query.trim().toLowerCase().replace(/\s+/g, '_');
  const matches = (
    needle ? zones.filter((zone) => zone.toLowerCase().includes(needle)) : [...new Set([value, localTimezone(), ...zones])]
  )
    .filter(Boolean)
    .slice(0, 40);
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setQuery('');
        setOpen(next);
      }}
    >
      <PopoverTrigger asChild>
        <button type="button" className={cn('date-field zone-field', className)} aria-label={`Time zone: ${value}`}>
          <span className="truncate">{value.replace(/_/g, ' ')}</span>
          <small>{timezoneOffsetLabel(value)}</small>
          <ChevronDown size={14} />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-[300px] p-1">
        <div className="zone-search">
          <Search size={15} />
          <input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search by city"
            aria-label="Search time zones"
          />
        </div>
        <div
          className="time-options"
          role="listbox"
          aria-label="Time zones"
          onWheel={(event) => event.stopPropagation()}
          onTouchMove={(event) => event.stopPropagation()}
        >
          {matches.map((zone) => (
            <button
              key={zone}
              type="button"
              role="option"
              aria-selected={zone === value}
              onClick={() => {
                onChange(zone);
                setOpen(false);
              }}
            >
              <span className="truncate">{zone.replace(/_/g, ' ')}</span>
              <small>{timezoneOffsetLabel(zone)}</small>
            </button>
          ))}
          {!matches.length && <p className="p-3 text-center text-[13px] text-muted-foreground">No time zones found</p>}
        </div>
      </PopoverContent>
    </Popover>
  );
}
