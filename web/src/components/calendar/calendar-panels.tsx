import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Copy, Keyboard, RefreshCw, Search, SlidersHorizontal } from 'lucide-react';
import { Choice } from '@/components/common';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Switch } from '@/components/ui/switch';
import { calendarApiError, getCalendarStatus, listEvents, type CalendarItem, type EventOccurrence } from '@/lib/calendar';
import {
  addDays,
  formatDayLabel,
  formatTime,
  occurrenceEnd,
  occurrenceKey,
  occurrenceStart,
  startOfDay,
  type TimeFormat,
  type WeekStart,
} from '@/lib/calendar-dates';
import type { CalendarPreferences } from '@/lib/calendar-preferences';
import { copyText } from '@/lib/storage';
import { SCOPES, type EditScope } from './event-dialog';

function PanelRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="view-option">
      <span>{label}</span>
      {children}
    </div>
  );
}

export function ViewOptions({
  prefs,
  onChange,
  onRefresh,
  onShortcuts,
}: {
  prefs: CalendarPreferences;
  onChange: (patch: Partial<CalendarPreferences>) => void;
  onRefresh: () => void;
  onShortcuts: () => void;
}) {
  const [open, setOpen] = useState(false);
  const toggles: ['weekends' | 'weekNumbers' | 'dimPast', string][] = [
    ['weekends', 'Show weekends'],
    ['weekNumbers', 'Show week numbers'],
    ['dimPast', 'Dim past events'],
  ];
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button type="button" className="icon-btn size-9" aria-label="View options" title="View options">
          <SlidersHorizontal size={18} />
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" sideOffset={8} className="w-[290px] p-2">
        <PanelRow label="Week starts on">
          <Choice
            label="Week starts on"
            className="w-32"
            value={String(prefs.weekStart)}
            onValueChange={(value) => onChange({ weekStart: Number(value) as WeekStart })}
            options={[
              { value: '1', label: 'Monday' },
              { value: '0', label: 'Sunday' },
              { value: '6', label: 'Saturday' },
            ]}
          />
        </PanelRow>
        <PanelRow label="Time format">
          <Choice
            label="Time format"
            className="w-32"
            value={prefs.timeFormat}
            onValueChange={(value) => onChange({ timeFormat: value as TimeFormat })}
            options={[
              { value: 'auto', label: 'Automatic' },
              { value: '24', label: '24-hour' },
              { value: '12', label: '12-hour' },
            ]}
          />
        </PanelRow>
        {toggles.map(([key, label]) => (
          <PanelRow key={key} label={label}>
            <Switch aria-label={label} checked={prefs[key]} onCheckedChange={(checked) => onChange({ [key]: checked })} />
          </PanelRow>
        ))}
        <div className="view-option-actions">
          <button
            type="button"
            onClick={() => {
              setOpen(false);
              onRefresh();
            }}
          >
            <RefreshCw size={15} /> Refresh
          </button>
          <button
            type="button"
            onClick={() => {
              setOpen(false);
              onShortcuts();
            }}
          >
            <Keyboard size={15} /> Keyboard shortcuts
          </button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

const SHORTCUTS: [string[], string][] = [
  [['N'], 'New event'],
  [['T'], 'Go to today'],
  [['←', '→'], 'Previous or next period'],
  [['D', 'W', 'M'], 'Day, week or month'],
  [['A', 'Y'], 'Agenda or year'],
  [['/'], 'Search events'],
  [['S'], 'Show or hide the sidebar'],
  [['?'], 'Show this list'],
];

export function ShortcutsDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="sm:max-w-[400px]" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>Keyboard shortcuts</DialogTitle>
        </DialogHeader>
        <dl className="shortcut-list">
          {SHORTCUTS.map(([keys, label]) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd>
                {keys.map((key) => (
                  <kbd key={key}>{key}</kbd>
                ))}
              </dd>
            </div>
          ))}
        </dl>
      </DialogContent>
    </Dialog>
  );
}

export function ConnectDialog({
  open,
  onClose,
  onManage,
}: {
  open: boolean;
  onClose: () => void;
  onManage: () => void;
}) {
  const [url, setUrl] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    if (!open) return;
    setError('');
    getCalendarStatus()
      .then((status) => setUrl(new URL(status.caldav_url, window.location.origin).href))
      .catch((failure) => setError(calendarApiError(failure, 'Could not load the sync address.')));
  }, [open]);
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="sm:max-w-[460px]">
        <DialogHeader>
          <DialogTitle>Sync with your devices</DialogTitle>
          <DialogDescription>
            Any app that supports CalDAV works, including Apple Calendar, Thunderbird and DAVx5.
          </DialogDescription>
        </DialogHeader>
        <ol className="connect-steps">
          <li>Create a device password in Settings.</li>
          <li>
            Add a CalDAV account in your calendar app with this address:
            {error ? (
              <p className="mt-2 text-destructive">{error}</p>
            ) : (
              <div className="connect-url">
                <code>{url || 'Loading…'}</code>
                <button
                  type="button"
                  className="icon-btn"
                  aria-label="Copy address"
                  disabled={!url}
                  onClick={() => void copyText(url, 'Address copied')}
                >
                  <Copy size={15} />
                </button>
              </div>
            )}
          </li>
          <li>Sign in with your email and the device password.</li>
        </ol>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Close
          </Button>
          <Button type="button" onClick={onManage}>
            Create a device password
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DeleteSeriesDialog({
  occurrence,
  onClose,
  onDelete,
}: {
  occurrence: EventOccurrence | null;
  onClose: () => void;
  onDelete: (occurrence: EventOccurrence, scope: EditScope) => void;
}) {
  const [scope, setScope] = useState<EditScope>('occurrence');
  useEffect(() => {
    if (occurrence) setScope('occurrence');
  }, [occurrence]);
  return (
    <Dialog open={Boolean(occurrence)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-[400px]">
        <DialogHeader>
          <DialogTitle>Delete repeating event</DialogTitle>
          <DialogDescription>“{occurrence?.title}” is part of a series.</DialogDescription>
        </DialogHeader>
        <div className="scope-options" role="radiogroup" aria-label="Events to delete">
          {SCOPES.map((option) => (
            <label key={option.value}>
              <input
                type="radio"
                name="delete-scope"
                checked={scope === option.value}
                onChange={() => setScope(option.value)}
              />
              {option.label}
            </label>
          ))}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" variant="destructive" onClick={() => occurrence && onDelete(occurrence, scope)}>
            Delete
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DeleteCalendarDialog({
  calendar,
  onClose,
  onDelete,
}: {
  calendar: CalendarItem | null;
  onClose: () => void;
  onDelete: (calendar: CalendarItem) => Promise<void>;
}) {
  const [deleting, setDeleting] = useState(false);
  return (
    <Dialog open={Boolean(calendar)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-[420px]">
        <DialogHeader>
          <DialogTitle>Delete “{calendar?.name}”?</DialogTitle>
          <DialogDescription>
            All of its events are deleted for you and everyone it is shared with. This cannot be undone.
            {calendar?.is_default && ' This is your default calendar, so an empty one takes its place.'}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={deleting}
            onClick={() => {
              if (!calendar) return;
              setDeleting(true);
              void onDelete(calendar).finally(() => setDeleting(false));
            }}
          >
            {deleting ? 'Deleting…' : 'Delete calendar'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const SEARCH_PAST_DAYS = 180;
const SEARCH_FUTURE_DAYS = 210;

export function EventSearch({
  open,
  onClose,
  timeFormat,
  onPick,
}: {
  open: boolean;
  onClose: () => void;
  timeFormat: TimeFormat;
  onPick: (occurrence: EventOccurrence) => void;
}) {
  const [query, setQuery] = useState('');
  const [events, setEvents] = useState<EventOccurrence[] | null>(null);
  const [error, setError] = useState('');
  const [active, setActive] = useState(0);

  useEffect(() => {
    if (!open) return;
    setQuery('');
    setEvents(null);
    setError('');
    let current = true;
    const today = startOfDay(new Date());
    listEvents(
      addDays(today, -SEARCH_PAST_DAYS).toISOString(),
      addDays(today, SEARCH_FUTURE_DAYS).toISOString(),
      [],
    )
      .then((items) => current && setEvents(items))
      .catch((failure) => current && setError(calendarApiError(failure, 'Could not search events.')));
    return () => {
      current = false;
    };
  }, [open]);

  const results = useMemo(() => {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length || !events) return [];
    const now = Date.now();
    const matches = events.filter((event) => {
      const text = [event.title, event.location, event.description, event.calendar_name, ...event.categories]
        .join(' ')
        .toLowerCase();
      return words.every((word) => text.includes(word));
    });
    // What is coming up matters most, nearest first; then the past, most recent first.
    const upcoming = matches.filter((event) => occurrenceEnd(event).getTime() >= now);
    const past = matches.filter((event) => occurrenceEnd(event).getTime() < now).reverse();
    return [...upcoming, ...past].slice(0, 50);
  }, [events, query]);

  useEffect(() => setActive(0), [query]);
  useEffect(() => {
    document.getElementById(`event-result-${active}`)?.scrollIntoView({ block: 'nearest' });
  }, [active]);

  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="event-search gap-0 p-0 sm:max-w-[560px]" showCloseButton={false}>
        <DialogTitle className="sr-only">Search events</DialogTitle>
        <DialogDescription className="sr-only">
          Searches titles, places and notes in the past six months and the next seven.
        </DialogDescription>
        <div className="event-search-field">
          <Search size={18} />
          <input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search events"
            aria-label="Search events"
            role="combobox"
            aria-expanded={results.length > 0}
            aria-controls="event-results"
            aria-activedescendant={results.length ? `event-result-${active}` : undefined}
            autoFocus
            onKeyDown={(event) => {
              if (event.key === 'ArrowDown') setActive((index) => Math.min(index + 1, results.length - 1));
              else if (event.key === 'ArrowUp') setActive((index) => Math.max(index - 1, 0));
              else if (event.key === 'Enter' && results[active]) onPick(results[active]);
              else return;
              event.preventDefault();
            }}
          />
          <kbd>Esc</kbd>
        </div>
        <div className="event-results" id="event-results" role="listbox" aria-label="Events">
          {results.map((event, index) => (
            <button
              key={occurrenceKey(event)}
              id={`event-result-${index}`}
              type="button"
              role="option"
              tabIndex={-1}
              aria-selected={index === active}
              onMouseMove={() => setActive(index)}
              onClick={() => onPick(event)}
            >
              <i style={{ background: event.calendar_color }} />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{event.title}</span>
                <span className="block truncate text-[12.5px] text-muted-foreground">
                  {event.location || event.calendar_name}
                </span>
              </span>
              <span className="text-right text-[12.5px] whitespace-nowrap text-muted-foreground">
                {formatDayLabel(occurrenceStart(event))}
                <br />
                {event.all_day ? 'All day' : formatTime(occurrenceStart(event), timeFormat)}
              </span>
            </button>
          ))}
          {!results.length && (
            <p>
              {error ||
                (!query.trim()
                  ? 'Find events by title, place or notes, from six months ago to seven months ahead.'
                  : events
                    ? `No events match “${query.trim()}”`
                    : 'Searching…')}
            </p>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
