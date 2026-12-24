import { useEffect, useImperativeHandle, useMemo, useRef, type CSSProperties, type Ref } from 'react';
import FullCalendar from '@fullcalendar/react';
import dayGridPlugin from '@fullcalendar/daygrid';
import timeGridPlugin from '@fullcalendar/timegrid';
import interactionPlugin, { type EventResizeDoneArg } from '@fullcalendar/interaction';
import type { DateSelectArg, EventContentArg, EventDropArg, EventInput } from '@fullcalendar/core';
import { MapPin, Repeat2 } from 'lucide-react';
import type { EventOccurrence } from '@/lib/calendar';
import {
  dayKey,
  formatHour,
  formatShortTime,
  isSameDay,
  occurrenceEnd,
  occurrenceKey,
  weekNumber,
} from '@/lib/calendar-dates';
import type { CalendarPreferences } from '@/lib/calendar-preferences';
import { cn } from '@/utils/cn';

const VIEWS = { month: 'dayGridMonth', week: 'timeGridWeek', day: 'timeGridDay' };
const PLUGINS = [dayGridPlugin, timeGridPlugin, interactionPlugin];
export type GridView = keyof typeof VIEWS;

export interface GridSelection {
  start: Date;
  end: Date;
  allDay: boolean;
  anchor: DOMRect;
}

export interface GridHandle {
  clearSelection: () => void;
}

function occurrenceOf(event: { extendedProps: Record<string, unknown> }) {
  return event.extendedProps.occurrence as EventOccurrence | undefined;
}

function toEventInput(occurrence: EventOccurrence): EventInput {
  return {
    id: occurrenceKey(occurrence),
    title: occurrence.title,
    start: occurrence.start,
    end: occurrence.end,
    allDay: occurrence.all_day,
    editable: occurrence.editable,
    extendedProps: { occurrence },
  };
}

function EventChip({ arg, prefs }: { arg: EventContentArg; prefs: CalendarPreferences }) {
  const occurrence = occurrenceOf(arg.event);
  // The times come from the grid, not the occurrence, so they track a drag in progress.
  const { start, end, allDay } = arg.event;
  const inTimeGrid = arg.view.type.startsWith('timeGrid') && !allDay;
  const minutes = start && end ? (end.getTime() - start.getTime()) / 60000 : 60;
  const bar = allDay || Boolean(start && end && !isSameDay(start, new Date(end.getTime() - 1)));
  return (
    <div
      className={cn(
        'event-chip',
        inTimeGrid ? 'event-block' : bar ? 'event-bar' : 'event-line',
        inTimeGrid && minutes <= 40 && 'event-compact',
        inTimeGrid && minutes < 75 && 'event-single',
        !occurrence && 'event-draft',
        occurrence?.status === 'CANCELLED' && 'event-cancelled',
        occurrence?.status === 'TENTATIVE' && 'event-tentative',
        occurrence && prefs.dimPast && !arg.isMirror && occurrenceEnd(occurrence) < new Date() && 'event-past',
      )}
      data-event-key={occurrence && !arg.isMirror ? occurrenceKey(occurrence) : undefined}
      style={{ '--event-color': occurrence?.calendar_color ?? 'var(--primary)' } as CSSProperties}
    >
      {!inTimeGrid && !allDay && arg.isStart && start && (
        <span className="event-time">{formatShortTime(start, prefs.timeFormat)}</span>
      )}
      <span className="event-title">{occurrence?.title ?? 'New event'}</span>
      {inTimeGrid && start && end && (
        <span className="event-time">
          {formatShortTime(start, prefs.timeFormat)}
          {minutes > 40 && ` – ${formatShortTime(end, prefs.timeFormat)}`}
        </span>
      )}
      {inTimeGrid && minutes >= 75 && occurrence?.location && (
        <span className="event-place">
          <MapPin size={11} />
          <span className="truncate">{occurrence.location}</span>
        </span>
      )}
      {occurrence?.recurring && (inTimeGrid || bar) && <Repeat2 size={11} className="event-repeat" aria-label="Repeats" />}
    </div>
  );
}

export function CalendarGrid({
  ref,
  view,
  cursor,
  events,
  prefs,
  onOpenEvent,
  onSelectRange,
  onMoveEvent,
  onOpenDay,
  onInteract,
}: {
  ref?: Ref<GridHandle>;
  view: GridView;
  cursor: Date;
  events: EventOccurrence[];
  prefs: CalendarPreferences;
  onOpenEvent: (occurrence: EventOccurrence, anchor: DOMRect) => void;
  onSelectRange: (selection: GridSelection) => void;
  onMoveEvent: (occurrence: EventOccurrence, start: Date, end: Date, allDay: boolean, revert: () => void) => void;
  onOpenDay: (day: Date) => void;
  onInteract: () => void;
}) {
  const calendar = useRef<FullCalendar>(null);
  const surface = useRef<HTMLDivElement>(null);
  const inputs = useMemo(() => events.map(toEventInput), [events]);
  const type = VIEWS[view];
  const cursorKey = dayKey(cursor);
  // Fixed for the life of the grid: open near the current time, not at midnight.
  const scrollTime = useMemo(() => `${String(Math.min(Math.max(new Date().getHours() - 2, 0), 14)).padStart(2, '0')}:00:00`, []);

  useImperativeHandle(ref, () => ({ clearSelection: () => calendar.current?.getApi().unselect() }), []);

  useEffect(() => {
    let active = true;
    // FullCalendar renders synchronously, which React does not allow inside an effect.
    queueMicrotask(() => {
      const api = active ? calendar.current?.getApi() : undefined;
      if (!api) return;
      if (api.view.type !== type) api.changeView(type, cursorKey);
      else if (dayKey(api.getDate()) !== cursorKey) api.gotoDate(cursorKey);
    });
    return () => {
      active = false;
    };
  }, [type, cursorKey]);

  function anchorFor(jsEvent: Event | null | undefined): DOMRect {
    const draft = surface.current?.querySelector('.event-draft');
    if (draft) return draft.getBoundingClientRect();
    const target = jsEvent?.target as Element | null;
    const cell = target?.closest?.('.fc-daygrid-day');
    if (cell) return cell.getBoundingClientRect();
    const point = jsEvent && 'clientX' in jsEvent ? (jsEvent as MouseEvent) : null;
    if (point) return new DOMRect(point.clientX, point.clientY, 1, 1);
    return surface.current?.getBoundingClientRect() ?? new DOMRect(innerWidth / 2, innerHeight / 3, 0, 0);
  }

  function handleSelect(arg: DateSelectArg) {
    onSelectRange({ start: arg.start, end: arg.end, allDay: arg.allDay, anchor: anchorFor(arg.jsEvent) });
  }

  function handleMove(arg: EventDropArg | EventResizeDoneArg) {
    const occurrence = occurrenceOf(arg.event);
    const { start, end, allDay } = arg.event;
    if (!occurrence?.editable || !start || !end) arg.revert();
    else onMoveEvent(occurrence, start, end, allDay, arg.revert);
  }

  return (
    <div className={cn('calendar-grid', `calendar-grid-${view}`)} ref={surface}>
      <FullCalendar
        ref={calendar}
        plugins={PLUGINS}
        initialView={type}
        initialDate={cursor}
        headerToolbar={false}
        height="100%"
        expandRows
        fixedWeekCount={false}
        firstDay={prefs.weekStart}
        weekends={prefs.weekends || view === 'day'}
        weekNumbers={prefs.weekNumbers && view !== 'day'}
        weekNumberContent={(arg) => weekNumber(arg.date, prefs.weekStart)}
        nowIndicator
        scrollTime={scrollTime}
        scrollTimeReset={false}
        slotDuration="00:30:00"
        slotLabelInterval="01:00"
        snapDuration="00:15:00"
        slotEventOverlap={false}
        eventMinHeight={22}
        allDayContent="All day"
        slotLabelContent={(arg) => formatHour(Math.floor((arg.time?.milliseconds ?? 0) / 3600000), prefs.timeFormat)}
        dayHeaderContent={(arg) =>
          view === 'month' ? (
            arg.date.toLocaleDateString(undefined, { weekday: 'short', timeZone: 'UTC' })
          ) : (
            <button
              type="button"
              className={cn('grid-day-header', arg.isToday && 'today')}
              aria-label={`Open ${arg.date.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' })}`}
              onClick={() => onOpenDay(arg.date)}
            >
              <span>{arg.date.toLocaleDateString(undefined, { weekday: 'short' })}</span>
              <strong>{arg.date.getDate()}</strong>
            </button>
          )
        }
        dayCellContent={(arg) =>
          view === 'month' ? (
            <button
              type="button"
              className={cn('grid-day-number', arg.isToday && 'today')}
              aria-label={`Open ${arg.date.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' })}`}
              onClick={() => onOpenDay(arg.date)}
            >
              {arg.date.getDate() === 1
                ? arg.date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
                : arg.date.getDate()}
            </button>
          ) : null
        }
        dayMaxEvents
        moreLinkContent={(arg) => `${arg.num} more`}
        dayPopoverFormat={{ weekday: 'long', month: 'long', day: 'numeric' }}
        events={inputs}
        eventContent={(arg) => <EventChip arg={arg} prefs={prefs} />}
        eventInteractive
        forceEventDuration
        defaultTimedEventDuration="01:00"
        editable
        eventResizableFromStart
        longPressDelay={350}
        selectable
        selectMirror
        unselectAuto={false}
        select={handleSelect}
        dateClick={(arg) => {
          // A mouse click also fires `select`; a tap only ever fires this.
          if (!arg.jsEvent?.type?.startsWith('touch')) return;
          const end = new Date(arg.date.getTime() + (arg.allDay ? 24 : 1) * 3600000);
          onSelectRange({ start: arg.date, end, allDay: arg.allDay, anchor: anchorFor(arg.jsEvent) });
        }}
        eventClick={(arg) => {
          const occurrence = occurrenceOf(arg.event);
          arg.jsEvent?.preventDefault();
          if (occurrence) onOpenEvent(occurrence, arg.el?.getBoundingClientRect() ?? anchorFor(arg.jsEvent));
        }}
        eventDragStart={onInteract}
        eventResizeStart={onInteract}
        eventDrop={handleMove}
        eventResize={handleMove}
      />
    </div>
  );
}
