import { useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react';
import {
  AlignLeft,
  Bell,
  CalendarDays,
  ChevronDown,
  Clock3,
  Globe2,
  Link2,
  MapPin,
  Repeat2,
  SlidersHorizontal,
  Trash2,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { useWorkspace } from '@/lib/workspace';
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
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import {
  calendarApiError,
  canWrite,
  createEvent,
  localTimezone,
  updateEvent,
  type CalendarItem,
  type EventDetail,
  type EventOccurrence,
  type EventPayload,
} from '@/lib/calendar';
import {
  addDays,
  dayKey,
  daysBetween,
  formatDuration,
  fromKeys,
  reminderLabel,
  timeKey,
  wallTimeInZone,
} from '@/lib/calendar-dates';
import type { CalendarPreferences } from '@/lib/calendar-preferences';
import {
  buildRecurrence,
  defaultUntil,
  describePosition,
  describeRecurrence,
  followStartDate,
  matchPreset,
  monthlyPosition,
  newRecurrence,
  parseRecurrence,
  recurrencePresets,
  weekdayCode,
  weekdayName,
  type Frequency,
  type Recurrence,
} from '@/lib/calendar-recurrence';
import { cn } from '@/utils/cn';
import { DateField, TimeField, TimezoneField } from './date-fields';

export type EditScope = 'series' | 'occurrence' | 'following';

export interface EventEditorInitial {
  /** Present when editing; `occurrence` is the instance that was opened. */
  occurrence?: EventOccurrence;
  detail?: EventDetail;
  /** Saves as a new event, prefilled from `detail`. */
  duplicate?: boolean;
  start?: Date;
  end?: Date;
  allDay?: boolean;
  title?: string;
  calendarId?: string;
}

interface Timing {
  allDay: boolean;
  startDay: string;
  startTime: string;
  endDay: string;
  endTime: string;
  timezone: string;
}

interface Draft extends Timing {
  title: string;
  calendarId: string;
  location: string;
  url: string;
  description: string;
  status: string;
  transparency: string;
  visibility: string;
  categories: string;
  reminders: number[];
  /** "keep" leaves a rule the form cannot show untouched. */
  recurrence: Recurrence | null | 'keep';
}

const REMINDERS = [0, 5, 10, 15, 30, 60, 120, 1440, 2880, 10080];
const ALL_DAY_REMINDERS = [0, 1440, 2880, 10080];
const WEEK = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'];
export const SCOPES: { value: EditScope; label: string }[] = [
  { value: 'occurrence', label: 'This event' },
  { value: 'following', label: 'This and following' },
  { value: 'series', label: 'All events' },
];

/** Ends are stored as the day after the last one; the form shows the last day itself. */
function allDayTiming(start: string, end: string, timezone: string): Timing {
  const startDay = start.slice(0, 10);
  const last = dayKey(addDays(fromKeys(end.slice(0, 10)), -1));
  return { allDay: true, startDay, startTime: '09:00', endDay: last < startDay ? startDay : last, endTime: '10:00', timezone };
}

function timedTiming(start: string, end: string, timezone: string): Timing {
  return {
    allDay: false,
    startDay: start.slice(0, 10),
    startTime: start.slice(11, 16),
    endDay: end.slice(0, 10),
    endTime: end.slice(11, 16),
    timezone,
  };
}

function seriesTiming(detail: EventDetail): Timing {
  return (detail.all_day ? allDayTiming : timedTiming)(detail.start_local, detail.end_local, detail.timezone);
}

function occurrenceTiming(occurrence: EventOccurrence, timezone: string): Timing {
  if (occurrence.all_day) return allDayTiming(occurrence.start, occurrence.end, timezone);
  return timedTiming(
    wallTimeInZone(new Date(occurrence.start), timezone),
    wallTimeInZone(new Date(occurrence.end), timezone),
    timezone,
  );
}

function createDraft(initial: EventEditorInitial, calendars: CalendarItem[], defaults?: { timed: number[]; allDay: number[] }): Draft {
  const { detail, occurrence } = initial;
  const writable = calendars.filter(canWrite);
  if (detail) {
    const single = occurrence?.recurrence_id ? occurrence : undefined;
    const source = single ?? detail;
    const seriesStart = detail.start_local.slice(0, 10);
    const timing = single ? occurrenceTiming(single, detail.timezone) : seriesTiming(detail);
    return {
      ...timing,
      title: source.title,
      calendarId: writable.some((calendar) => calendar.id === detail.calendar_id)
        ? detail.calendar_id
        : (writable[0]?.id ?? ''),
      location: source.location,
      url: source.url,
      description: source.description,
      status: source.status,
      transparency: source.transparency,
      visibility: detail.visibility,
      categories: source.categories.join(', '),
      reminders: source.reminders.map((reminder) => reminder.minutes_before),
      // A copy of one event from a series stands on its own.
      recurrence:
        detail.rrule && !(initial.duplicate && single)
          ? (parseRecurrence(detail.rrule, seriesStart, detail.timezone) ?? 'keep')
          : null,
    };
  }
  const start = initial.start ?? new Date();
  const end = initial.end ?? new Date(start.getTime() + 60 * 60 * 1000);
  const zone = localTimezone();
  return {
    ...(initial.allDay
      ? allDayTiming(dayKey(start), dayKey(end), zone)
      : timedTiming(`${dayKey(start)}T${timeKey(start)}`, `${dayKey(end)}T${timeKey(end)}`, zone)),
    title: initial.title ?? '',
    calendarId:
      writable.find((calendar) => calendar.id === initial.calendarId)?.id ??
      writable.find((calendar) => calendar.is_default)?.id ??
      writable[0]?.id ??
      '',
    location: '',
    url: '',
    description: '',
    status: 'CONFIRMED',
    transparency: 'OPAQUE',
    visibility: 'PUBLIC',
    categories: '',
    reminders: [...(initial.allDay ? (defaults?.allDay ?? []) : (defaults?.timed ?? []))],
    recurrence: null,
  };
}

function Field({ icon, children, className }: { icon?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <div className={cn('editor-field', className)}>
      <span className="editor-icon">{icon}</span>
      <div className="min-w-0">{children}</div>
    </div>
  );
}

function RecurrenceField({
  rule,
  original,
  startDay,
  timezone,
  prefs,
  onChange,
}: {
  rule: Draft['recurrence'];
  original: string;
  startDay: string;
  timezone: string;
  prefs: CalendarPreferences;
  onChange: (rule: Recurrence | null) => void;
}) {
  const [custom, setCustom] = useState(rule !== 'keep' && matchPreset(rule, startDay) === 'custom');
  const presets = recurrencePresets(startDay);
  const current = rule === 'keep' ? null : rule;
  const value = rule === 'keep' ? 'keep' : custom ? 'custom' : matchPreset(rule, startDay);

  function choose(id: string) {
    setCustom(id === 'custom');
    if (id === 'custom') onChange(current ?? newRecurrence('WEEKLY', [weekdayCode(startDay)]));
    else onChange(presets.find((preset) => preset.id === id)?.rule ?? null);
  }

  function setFrequency(freq: Frequency) {
    if (current) onChange({ ...current, freq, byDay: freq === 'WEEKLY' ? [weekdayCode(startDay)] : [] });
  }

  const units: [Frequency, string][] = [
    ['DAILY', 'day'],
    ['WEEKLY', 'week'],
    ['MONTHLY', 'month'],
    ['YEARLY', 'year'],
  ];
  const position = monthlyPosition(startDay);
  return (
    <>
      <Choice
        label="Repeat"
        value={value}
        onValueChange={choose}
        className="max-w-[320px]"
        options={[
          ...(rule === 'keep' ? [{ value: 'keep', label: describeRecurrence(original, startDay, timezone) }] : []),
          ...presets.map((preset) => ({ value: preset.id, label: preset.label })),
          { value: 'custom', label: 'Custom…' },
        ]}
      />
      {custom && current && (
        <div className="repeat-panel">
          <div className="repeat-line">
            <span>Every</span>
            <Input
              type="number"
              min={1}
              max={99}
              aria-label="Repeat interval"
              className="w-16"
              value={current.interval}
              onChange={(event) =>
                onChange({ ...current, interval: Math.min(99, Math.max(1, Number(event.target.value) || 1)) })
              }
            />
            <Choice
              label="Repeat unit"
              className="w-28"
              value={current.freq}
              onValueChange={(freq) => setFrequency(freq as Frequency)}
              options={units.map(([freq, unit]) => ({ value: freq, label: current.interval === 1 ? unit : `${unit}s` }))}
            />
          </div>
          {current.freq === 'WEEKLY' && (
            <div className="repeat-line" role="group" aria-label="Repeat on">
              {WEEK.map((code) => {
                const active = current.byDay.includes(code);
                return (
                  <button
                    key={code}
                    type="button"
                    className="weekday-toggle"
                    aria-pressed={active}
                    aria-label={weekdayName(code)}
                    onClick={() => {
                      const next = active ? current.byDay.filter((day) => day !== code) : [...current.byDay, code];
                      if (next.length) onChange({ ...current, byDay: WEEK.filter((day) => next.includes(day)) });
                    }}
                  >
                    {weekdayName(code, 'short').slice(0, 2)}
                  </button>
                );
              })}
            </div>
          )}
          {current.freq === 'MONTHLY' && (
            <Choice
              label="Day of the month"
              className="max-w-[260px]"
              value={current.byDay.length ? 'position' : 'date'}
              onValueChange={(mode) => onChange({ ...current, byDay: mode === 'position' ? [position] : [] })}
              options={[
                { value: 'date', label: `On day ${fromKeys(startDay).getDate()}` },
                { value: 'position', label: `On the ${describePosition(position)}` },
              ]}
            />
          )}
          <div className="repeat-line">
            <span>Ends</span>
            <Choice
              label="Repeat ends"
              className="w-28"
              value={current.ends}
              onValueChange={(ends) =>
                onChange({
                  ...current,
                  ends: ends as Recurrence['ends'],
                  until: ends === 'until' ? current.until || defaultUntil(startDay, current.freq) : current.until,
                })
              }
              options={[
                { value: 'never', label: 'never' },
                { value: 'until', label: 'on' },
                { value: 'count', label: 'after' },
              ]}
            />
            {current.ends === 'until' && (
              <DateField
                label="Last day"
                value={current.until}
                weekStart={prefs.weekStart}
                invalid={current.until < startDay}
                onChange={(until) => onChange({ ...current, until })}
              />
            )}
            {current.ends === 'count' && (
              <>
                <Input
                  type="number"
                  min={1}
                  max={999}
                  aria-label="Number of events"
                  className="w-20"
                  value={current.count}
                  onChange={(event) =>
                    onChange({ ...current, count: Math.min(999, Math.max(1, Number(event.target.value) || 1)) })
                  }
                />
                <span>{current.count === 1 ? 'time' : 'times'}</span>
              </>
            )}
          </div>
        </div>
      )}
    </>
  );
}

export function EventEditor({
  open,
  onClose,
  calendars,
  initial,
  prefs,
  onSaved,
  onDelete,
}: {
  open: boolean;
  onClose: () => void;
  calendars: CalendarItem[];
  /** Read once: give the editor a new `key` for each event it opens. */
  initial: EventEditorInitial;
  prefs: CalendarPreferences;
  onSaved: (start: Date) => void;
  onDelete: (occurrence: EventOccurrence) => void;
}) {
  const { detail, occurrence } = initial;
  const { prefs: userPrefs } = useWorkspace();
  const editing = Boolean(detail && !initial.duplicate);
  const recurring = editing && Boolean(occurrence?.recurrence_id && detail?.recurring);
  const [original] = useState(() =>
    createDraft(initial, calendars, {
      timed: userPrefs.defaultTimedReminders,
      allDay: userPrefs.defaultAllDayReminders,
    }),
  );
  const [draft, setDraft] = useState(original);
  const [scope, setScope] = useState<EditScope>(recurring ? 'occurrence' : 'series');
  const [showZone, setShowZone] = useState(!original.allDay && original.timezone !== localTimezone());
  const [showMore, setShowMore] = useState(
    Boolean(original.url || original.categories) ||
      original.status !== 'CONFIRMED' ||
      original.transparency !== 'OPAQUE' ||
      original.visibility !== 'PUBLIC',
  );
  const [attempted, setAttempted] = useState(false);
  const [saving, setSaving] = useState(false);
  const [discarding, setDiscarding] = useState(false);
  const titleField = useRef<HTMLInputElement>(null);
  const writable = useMemo(() => calendars.filter(canWrite), [calendars]);
  const dirty = JSON.stringify(draft) !== JSON.stringify(original);

  const start = fromKeys(draft.startDay, draft.allDay ? undefined : draft.startTime);
  const end = fromKeys(draft.endDay, draft.allDay ? undefined : draft.endTime);
  const badTimes = draft.allDay ? end < start : end <= start;
  const minutes = Math.round((end.getTime() - start.getTime()) / 60000);
  const length = draft.allDay ? daysBetween(start, end) + 1 : 0;

  function set(patch: Partial<Draft>) {
    setDraft((current) => ({ ...current, ...patch }));
  }

  /** Moving the start carries the end with it, so the event keeps its length. */
  function moveStart(startDay: string, startTime: string) {
    setDraft((current) => {
      const from = fromKeys(current.startDay, current.startTime);
      const to = fromKeys(startDay, startTime);
      const movedEnd = new Date(fromKeys(current.endDay, current.endTime).getTime() + (to.getTime() - from.getTime()));
      return {
        ...current,
        startDay,
        startTime,
        endDay: current.allDay
          ? dayKey(addDays(fromKeys(current.endDay), daysBetween(from, to)))
          : dayKey(movedEnd),
        endTime: current.allDay ? current.endTime : timeKey(movedEnd),
        recurrence:
          current.recurrence && current.recurrence !== 'keep'
            ? followStartDate(current.recurrence, current.startDay, startDay)
            : current.recurrence,
      };
    });
  }

  function setEndTime(endTime: string) {
    setDraft((current) => {
      // On a one-day event an earlier end time means it runs past midnight.
      const sameDay = current.endDay === current.startDay;
      const nextDay = dayKey(addDays(fromKeys(current.startDay), 1));
      if (sameDay && endTime <= current.startTime) return { ...current, endTime, endDay: nextDay };
      if (current.endDay === nextDay && current.endTime <= current.startTime && endTime > current.startTime)
        return { ...current, endTime, endDay: current.startDay };
      return { ...current, endTime };
    });
  }

  function toggleAllDay(allDay: boolean) {
    setDraft((current) => ({
      ...current,
      allDay,
      // All-day events carry their calendar's zone, which is not the one a time typed here is meant in.
      timezone: !allDay && original.allDay ? localTimezone() : current.timezone,
      endTime:
        !allDay && current.startDay === current.endDay && current.endTime <= current.startTime
          ? timeKey(new Date(fromKeys(current.startDay, current.startTime).getTime() + 60 * 60 * 1000))
          : current.endTime,
    }));
  }

  function changeScope(next: EditScope) {
    setScope(next);
    if (!detail || !occurrence) return;
    // A series is anchored to its first event, so its dates differ from the one that was opened.
    set(next === 'series' ? seriesTiming(detail) : occurrenceTiming(occurrence, detail.timezone));
  }

  function payload(): EventPayload {
    const rrule =
      draft.recurrence === 'keep' ? undefined : buildRecurrence(draft.recurrence, draft.allDay, draft.timezone);
    const ruleChanged =
      !editing ||
      JSON.stringify(draft.recurrence) !== JSON.stringify(original.recurrence) ||
      draft.allDay !== original.allDay;
    return {
      calendar_id: draft.calendarId,
      title: draft.title.trim(),
      description: draft.description,
      location: draft.location,
      url: draft.url,
      status: draft.status,
      transparency: draft.transparency,
      visibility: draft.visibility,
      categories: draft.categories
        .split(',')
        .map((entry) => entry.trim())
        .filter(Boolean),
      reminders: draft.reminders.map((minutes_before) => ({ minutes_before })),
      timezone: draft.timezone,
      all_day: draft.allDay,
      start_local: draft.allDay ? draft.startDay : `${draft.startDay}T${draft.startTime}`,
      end_local: draft.allDay ? dayKey(addDays(end, 1)) : `${draft.endDay}T${draft.endTime}`,
      // An untouched rule is left out so the stored one, with all its detail, stays in place.
      rrule: ruleChanged && scope !== 'occurrence' ? (rrule ?? detail?.rrule) : undefined,
      scope,
      recurrence_id: recurring ? occurrence?.recurrence_id : undefined,
    };
  }

  async function save(event?: FormEvent) {
    event?.preventDefault();
    if (saving) return;
    setAttempted(true);
    if (!draft.title.trim()) {
      titleField.current?.focus();
      return;
    }
    if (badTimes || !draft.calendarId) return;
    setSaving(true);
    try {
      if (editing && detail) await updateEvent(detail.id, payload());
      else await createEvent(payload());
      toast.success(editing ? 'Event updated' : 'Event created');
      onClose();
      onSaved(start);
    } catch (error) {
      toast.error(calendarApiError(error, 'Could not save the event.'));
    } finally {
      setSaving(false);
    }
  }

  function requestClose() {
    if (dirty && !saving) setDiscarding(true);
    else onClose();
  }

  const reminderOptions = (draft.allDay ? ALL_DAY_REMINDERS : REMINDERS).filter(
    (minutes) => !draft.reminders.includes(minutes),
  );
  const heading = editing ? 'Edit event' : 'New event';

  return (
    <Dialog open={open} onOpenChange={(next) => !next && requestClose()}>
      <DialogContent className="event-editor gap-0 p-0 sm:max-w-[620px]" showCloseButton={false}>
        <form
          onSubmit={save}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) void save();
          }}
        >
          <header className="editor-header">
            <DialogTitle className="editor-heading">{heading}</DialogTitle>
            <DialogDescription className="sr-only">Set the title, time and details of this event.</DialogDescription>
            <button type="button" className="icon-btn" aria-label="Close" onClick={requestClose}>
              <X size={18} />
            </button>
          </header>

          <div className="editor-body">
            <Field className="editor-title-field">
              <input
                ref={titleField}
                className="editor-title"
                value={draft.title}
                onChange={(event) => set({ title: event.target.value })}
                placeholder="Add a title"
                aria-label="Title"
                aria-invalid={attempted && !draft.title.trim()}
                autoFocus
              />
              {attempted && !draft.title.trim() && <p className="editor-error">Give the event a title.</p>}
            </Field>

            {recurring && (
              <Field icon={<Repeat2 size={17} />}>
                <div className="segmented" role="radiogroup" aria-label="Apply changes to">
                  {SCOPES.map((option) => (
                    <button
                      key={option.value}
                      type="button"
                      role="radio"
                      aria-checked={scope === option.value}
                      onClick={() => changeScope(option.value)}
                    >
                      {option.label}
                    </button>
                  ))}
                </div>
                {scope === 'series' && (
                  <p className="editor-hint">The date below is the first event in the series.</p>
                )}
              </Field>
            )}

            <Field icon={<Clock3 size={17} />}>
              <div className="editor-when">
                <DateField
                  label="Start date"
                  value={draft.startDay}
                  weekStart={prefs.weekStart}
                  onChange={(day) => moveStart(day, draft.startTime)}
                />
                {!draft.allDay && (
                  <TimeField
                    label="Start time"
                    value={draft.startTime}
                    format={prefs.timeFormat}
                    onChange={(time) => moveStart(draft.startDay, time)}
                  />
                )}
                <span className="text-muted-foreground">to</span>
                {!draft.allDay && (
                  <TimeField
                    label="End time"
                    value={draft.endTime}
                    format={prefs.timeFormat}
                    from={draft.startDay === draft.endDay || minutes < 1440 ? draft.startTime : undefined}
                    invalid={badTimes}
                    onChange={setEndTime}
                  />
                )}
                {(draft.allDay || draft.startDay !== draft.endDay) && (
                  <DateField
                    label="End date"
                    value={draft.endDay}
                    weekStart={prefs.weekStart}
                    invalid={badTimes}
                    onChange={(endDay) => set({ endDay })}
                  />
                )}
                <span className="editor-length">
                  {badTimes
                    ? ''
                    : draft.allDay
                      ? `${length} day${length === 1 ? '' : 's'}`
                      : minutes < 1440
                        ? formatDuration(minutes)
                        : ''}
                </span>
              </div>
              {badTimes && <p className="editor-error">The event has to end after it starts.</p>}
              <div className="editor-options">
                <label>
                  <Switch checked={draft.allDay} onCheckedChange={toggleAllDay} />
                  All day
                </label>
                {!draft.allDay && draft.startDay === draft.endDay && (
                  <button
                    type="button"
                    className="text-btn"
                    onClick={() => set({ endDay: dayKey(addDays(fromKeys(draft.startDay), 1)) })}
                  >
                    Ends another day
                  </button>
                )}
                {!draft.allDay && !showZone && (
                  <button type="button" className="text-btn" onClick={() => setShowZone(true)}>
                    <Globe2 size={14} />
                    Time zone
                  </button>
                )}
              </div>
              {!draft.allDay && showZone && (
                <TimezoneField className="mt-2" value={draft.timezone} onChange={(timezone) => set({ timezone })} />
              )}
            </Field>

            {scope !== 'occurrence' && (
              <Field icon={<Repeat2 size={17} />}>
                <RecurrenceField
                  rule={draft.recurrence}
                  original={detail?.rrule ?? ''}
                  startDay={draft.startDay}
                  timezone={draft.timezone}
                  prefs={prefs}
                  onChange={(recurrence) => set({ recurrence })}
                />
              </Field>
            )}

            <Field icon={<CalendarDays size={17} />}>
              {/* Moving a single event of a series would take the whole series with it. */}
              <Select
                value={draft.calendarId}
                onValueChange={(calendarId) => set({ calendarId })}
                disabled={recurring && scope === 'occurrence'}
              >
                <SelectTrigger className="w-full max-w-[320px] shadow-none" aria-label="Calendar">
                  <SelectValue placeholder="Choose a calendar" />
                </SelectTrigger>
                <SelectContent position="popper">
                  {writable.map((calendar) => (
                    <SelectItem key={calendar.id} value={calendar.id}>
                      <span className="flex items-center gap-2">
                        <span className="size-2.5 rounded-full" style={{ background: calendar.effective_color }} />
                        {calendar.name}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            <Field icon={<MapPin size={17} />}>
              <Input
                value={draft.location}
                onChange={(event) => set({ location: event.target.value })}
                placeholder="Add a place or a video call link"
                aria-label="Location"
              />
            </Field>

            <Field icon={<Bell size={17} />}>
              <div className="flex flex-wrap items-center gap-1.5">
                {draft.reminders.map((minutes) => (
                  <span key={minutes} className="editor-chip">
                    {reminderLabel(minutes)}
                    <button
                      type="button"
                      aria-label={`Remove reminder: ${reminderLabel(minutes)}`}
                      onClick={() => set({ reminders: draft.reminders.filter((entry) => entry !== minutes) })}
                    >
                      <X size={13} />
                    </button>
                  </span>
                ))}
                <Select
                  value=""
                  onValueChange={(value) =>
                    set({ reminders: [...draft.reminders, Number(value)].sort((a, b) => a - b) })
                  }
                >
                  <SelectTrigger size="sm" className="shadow-none" aria-label="Add a reminder">
                    <SelectValue placeholder={draft.reminders.length ? 'Add another' : 'Add a reminder'} />
                  </SelectTrigger>
                  <SelectContent position="popper">
                    {reminderOptions.map((minutes) => (
                      <SelectItem key={minutes} value={String(minutes)}>
                        {reminderLabel(minutes)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </Field>

            <Field icon={<AlignLeft size={17} />}>
              <textarea
                className="editor-notes"
                rows={3}
                value={draft.description}
                onChange={(event) => set({ description: event.target.value })}
                placeholder="Add notes or an agenda"
                aria-label="Notes"
              />
            </Field>

            <Field icon={<SlidersHorizontal size={17} />}>
              <button
                type="button"
                className="text-btn h-9"
                aria-expanded={showMore}
                onClick={() => setShowMore(!showMore)}
              >
                More options
                <ChevronDown size={15} className={cn('transition-transform', showMore && 'rotate-180')} />
              </button>
              {showMore && (
                <div className="editor-more">
                  <label>
                    Show as
                    <Choice
                      label="Show as"
                      value={draft.transparency}
                      onValueChange={(transparency) => set({ transparency })}
                      options={[
                        { value: 'OPAQUE', label: 'Busy' },
                        { value: 'TRANSPARENT', label: 'Free' },
                      ]}
                    />
                  </label>
                  <label>
                    Status
                    <Choice
                      label="Status"
                      value={draft.status}
                      onValueChange={(status) => set({ status })}
                      options={[
                        { value: 'CONFIRMED', label: 'Confirmed' },
                        { value: 'TENTATIVE', label: 'Tentative' },
                        { value: 'CANCELLED', label: 'Cancelled' },
                      ]}
                    />
                  </label>
                  <label>
                    Visibility
                    <Choice
                      label="Visibility"
                      value={draft.visibility}
                      onValueChange={(visibility) => set({ visibility })}
                      options={[
                        { value: 'PUBLIC', label: 'Public' },
                        { value: 'PRIVATE', label: 'Private' },
                      ]}
                    />
                  </label>
                  <label>
                    Tags
                    <Input
                      value={draft.categories}
                      onChange={(event) => set({ categories: event.target.value })}
                      placeholder="Work, travel"
                    />
                  </label>
                  <label className="col-span-full">
                    Link
                    <span className="relative">
                      <Link2 size={15} className="absolute top-1/2 left-3 -translate-y-1/2 text-muted-foreground" />
                      <Input
                        className="pl-9"
                        value={draft.url}
                        onChange={(event) => set({ url: event.target.value })}
                        placeholder="https://"
                      />
                    </span>
                  </label>
                </div>
              )}
            </Field>
          </div>

          <footer className="editor-footer">
            {editing && occurrence && (
              <Button
                type="button"
                variant="ghost"
                className="text-destructive hover:text-destructive"
                onClick={() => {
                  onClose();
                  onDelete(occurrence);
                }}
              >
                <Trash2 /> <span className="max-sm:sr-only">Delete</span>
              </Button>
            )}
            <span className="flex-1" />
            <Button type="button" variant="outline" onClick={requestClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={saving || !writable.length}>
              {saving ? 'Saving…' : editing ? 'Save changes' : 'Create event'}
            </Button>
          </footer>
        </form>

        <Dialog open={discarding} onOpenChange={setDiscarding}>
          <DialogContent className="sm:max-w-[400px]" showCloseButton={false}>
            <DialogHeader>
              <DialogTitle>Discard changes?</DialogTitle>
              <DialogDescription>What you entered for this event has not been saved.</DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDiscarding(false)}>
                Keep editing
              </Button>
              <Button
                type="button"
                variant="destructive"
                onClick={() => {
                  setDiscarding(false);
                  onClose();
                }}
              >
                Discard
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </DialogContent>
    </Dialog>
  );
}
