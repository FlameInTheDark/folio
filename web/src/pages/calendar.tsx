import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { CalendarX2, ChevronLeft, ChevronRight, FileUp, PanelLeft, Plus, RefreshCw, Search } from 'lucide-react';
import { toast } from 'sonner';
import { AgendaRow, AgendaView } from '@/components/calendar/agenda-view';
import { AnchoredPopover } from '@/components/calendar/anchored-popover';
import { CalendarFormDialog, ImportCalendarDialog, ShareCalendarDialog } from '@/components/calendar/calendar-dialogs';
import { CalendarGrid, type GridHandle, type GridSelection } from '@/components/calendar/calendar-grid';
import {
  ConnectDialog,
  DeleteCalendarDialog,
  DeleteSeriesDialog,
  EventSearch,
  ShortcutsDialog,
  ViewOptions,
} from '@/components/calendar/calendar-panels';
import { CalendarSidebar, type CalendarSidebarProps } from '@/components/calendar/calendar-sidebar';
import { EventDetails } from '@/components/calendar/event-details';
import { EventEditor, type EditScope, type EventEditorInitial } from '@/components/calendar/event-dialog';
import { MonthPicker } from '@/components/calendar/month-picker';
import { QuickCreate } from '@/components/calendar/quick-create';
import { YearView } from '@/components/calendar/year-view';
import { Choice } from '@/components/common';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet';
import {
  announceCalendarChange,
  calendarApiError,
  canWrite,
  deleteCalendar,
  deleteEvent,
  exportCalendarBlob,
  exportEventBlob,
  getEvent,
  importICS,
  listCalendars,
  localTimezone,
  occurrenceFromDetail,
  triggerDownload,
  updateCalendar,
  updateCalendarPreference,
  updateEvent,
  type CalendarItem,
  type EventOccurrence,
} from '@/lib/calendar';
import {
  dayKey,
  formatDayLabel,
  groupByDay,
  isSameDay,
  occurrenceEnd,
  occurrenceKey,
  occurrenceStart,
  shiftCursor,
  startOfDay,
  viewRange,
  viewTitle,
  wallTimeInZone,
  type CalendarView,
} from '@/lib/calendar-dates';
import { useEventRange, useEventStore } from '@/lib/calendar-events';
import { useCalendarPreferences } from '@/lib/calendar-preferences';
import { useMediaQuery } from '@/lib/media';
import { useRoute } from '@/lib/navigation';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';
import './calendar.css';

const VIEWS: { value: CalendarView; label: string }[] = [
  { value: 'day', label: 'Day' },
  { value: 'week', label: 'Week' },
  { value: 'month', label: 'Month' },
  { value: 'year', label: 'Year' },
  { value: 'agenda', label: 'Agenda' },
];
const REFRESH_MS = 5 * 60 * 1000;

type Overlay =
  | { kind: 'event'; occurrence: EventOccurrence; anchor: DOMRect | null }
  | { kind: 'create'; selection: GridSelection };
type Panel =
  | { kind: 'calendar'; calendar: CalendarItem | null }
  | { kind: 'share'; calendar: CalendarItem }
  | { kind: 'import'; file: File | null }
  | { kind: 'search' }
  | { kind: 'shortcuts' }
  | { kind: 'connect' };

export function CalendarPage() {
  const { go } = useWorkspace();
  const { query } = useRoute();
  const linkedEventId = query.get('event') ?? '';
  const compact = useMediaQuery('(max-width: 1080px)');
  const narrow = useMediaQuery('(max-width: 1380px)');
  const phone = useMediaQuery('(max-width: 640px)');
  const [prefs, setPrefs] = useCalendarPreferences();
  const { view, weekStart, timeFormat } = prefs;

  const [calendars, setCalendars] = useState<CalendarItem[] | null>(null);
  const [error, setError] = useState('');
  const [cursor, setCursor] = useState(() => startOfDay(new Date()));
  const [pickerMonth, setPickerMonth] = useState(cursor);
  const [drawer, setDrawer] = useState(false);
  const [overlay, setOverlay] = useState<Overlay | null>(null);
  const [overlayOpen, setOverlayOpen] = useState(false);
  const [editor, setEditor] = useState<{ id: number; initial: EventEditorInitial } | null>(null);
  const [editorOpen, setEditorOpen] = useState(false);
  const [panel, setPanel] = useState<Panel | null>(null);
  const [deleting, setDeleting] = useState<EventOccurrence | null>(null);
  const [deletingCalendar, setDeletingCalendar] = useState<CalendarItem | null>(null);
  const [opening, setOpening] = useState(false);
  const [dropping, setDropping] = useState(false);
  const [found, setFound] = useState<EventOccurrence | null>(null);
  const [openedLink, setOpenedLink] = useState('');
  const grid = useRef<GridHandle>(null);
  const content = useRef<HTMLDivElement>(null);
  const dismissing = useRef(false);

  const store = useEventStore();
  const range = useMemo(() => viewRange(view, cursor, weekStart), [view, cursor, weekStart]);
  const pickerRange = useMemo(() => viewRange('month', pickerMonth, weekStart), [pickerMonth, weekStart]);
  const main = useEventRange(store, range, calendars !== null);
  const picker = useEventRange(store, pickerRange, calendars !== null);

  // Events take their color, name and visibility from the calendar list, so those change at once.
  const decorate = useCallback(
    (items: EventOccurrence[]) => {
      const byId = new Map(calendars?.map((calendar) => [calendar.id, calendar]));
      return items.flatMap((item) => {
        const calendar = byId.get(item.calendar_id);
        if (!calendar || calendar.hidden) return [];
        return [{ ...item, calendar_color: calendar.effective_color, calendar_name: calendar.name }];
      });
    },
    [calendars],
  );
  const events = useMemo(() => decorate(main.events), [decorate, main.events]);
  const markers = useMemo(() => {
    const days = new Map<string, string[]>();
    for (const [day, items] of groupByDay(decorate(picker.events), pickerRange))
      days.set(day, [...new Set(items.map((item) => item.calendar_color))]);
    return days;
  }, [decorate, picker.events, pickerRange]);

  const loadCalendars = useCallback(async () => {
    try {
      setCalendars(await listCalendars());
      setError('');
    } catch (failure) {
      // Only shown when there is nothing on screen yet; a failed refresh keeps the current view.
      setError(calendarApiError(failure, 'Could not load calendars.'));
    }
  }, []);

  const { refresh } = store;
  const reload = useCallback(() => {
    void loadCalendars();
    refresh();
  }, [loadCalendars, refresh]);

  function changed() {
    refresh();
    announceCalendarChange();
  }

  useEffect(() => void loadCalendars(), [loadCalendars]);
  useEffect(() => setPickerMonth(cursor), [cursor]);

  // Other devices sync over CalDAV, so catch up when the user comes back and now and then in between.
  useEffect(() => {
    let last = Date.now();
    const catchUp = () => {
      if (document.hidden || Date.now() - last < 60000) return;
      last = Date.now();
      reload();
    };
    const timer = window.setInterval(catchUp, REFRESH_MS);
    window.addEventListener('focus', catchUp);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', catchUp);
    };
  }, [reload]);

  // A search result opens once its period has loaded and its event is on screen.
  useEffect(() => {
    if (!found || !main.ready) return;
    const timer = window.setTimeout(() => {
      const element = content.current?.querySelector(`[data-event-key="${CSS.escape(occurrenceKey(found))}"]`);
      element?.scrollIntoView({ block: 'center' });
      openEvent(found, element?.getBoundingClientRect() ?? null);
      setFound(null);
    }, 150);
    return () => window.clearTimeout(timer);
  }, [found, main.ready]);

  function setView(next: CalendarView) {
    closeOverlay();
    setPrefs({ view: next });
  }

  function openDay(day: Date) {
    setCursor(startOfDay(day));
    setView('day');
  }

  function goToday() {
    closeOverlay();
    setCursor(startOfDay(new Date()));
  }

  function move(direction: 1 | -1) {
    closeOverlay();
    const next = shiftCursor(view, cursor, direction);
    const today = startOfDay(new Date());
    const landsOnToday = view === 'month' && viewTitle('month', next, weekStart) === viewTitle('month', today, weekStart);
    setCursor(landsOnToday ? today : next);
  }

  function closeOverlay() {
    setOverlayOpen(false);
    grid.current?.clearSelection();
  }

  function openEvent(occurrence: EventOccurrence, anchor: DOMRect | null) {
    grid.current?.clearSelection();
    setOverlay({ kind: 'event', occurrence, anchor });
    setOverlayOpen(true);
  }

  // Chat cards link here with ?event=ID so a mentioned event opens its details directly.
  useEffect(() => {
    if (!linkedEventId || openedLink === linkedEventId || !calendars) return;
    let active = true;
    getEvent(linkedEventId)
      .then((detail) => {
        if (!active) return;
        const calendar = calendars.find((item) => item.id === detail.calendar_id);
        const occurrence = occurrenceFromDetail(detail, calendar);
        const start = occurrenceStart(occurrence);
        if (!Number.isNaN(start.getTime())) {
          setCursor(startOfDay(start));
          setPickerMonth(startOfDay(start));
        }
        openEvent(occurrence, null);
        setOpenedLink(linkedEventId);
      })
      .catch(() => {
        if (!active) return;
        setOpenedLink(linkedEventId);
        toast.error('Could not open this event.');
      });
    return () => {
      active = false;
    };
  }, [calendars, linkedEventId, openedLink]);

  function openEditor(initial: EventEditorInitial) {
    closeOverlay();
    setEditor((current) => ({ id: (current?.id ?? 0) + 1, initial }));
    setEditorOpen(true);
  }

  const writable = (calendars ?? []).filter(canWrite);
  const defaultCalendar =
    writable.find((calendar) => calendar.is_default && !calendar.hidden) ??
    writable.find((calendar) => !calendar.hidden) ??
    writable[0];

  function selectRange(selection: GridSelection) {
    // The click that dismisses a popover should not also start a new event.
    if (dismissing.current || !defaultCalendar) {
      grid.current?.clearSelection();
      return;
    }
    if (phone) openEditor({ ...selection, calendarId: defaultCalendar.id });
    else {
      setOverlay({ kind: 'create', selection });
      setOverlayOpen(true);
    }
  }

  function newEvent(day?: Date) {
    if (!defaultCalendar) return;
    const now = new Date();
    const target = day ?? (view === 'year' || (now >= range.start && now < range.end) ? now : cursor);
    const start = isSameDay(target, now)
      ? new Date(Math.ceil((now.getTime() + 1) / 1800000) * 1800000)
      : new Date(target.getFullYear(), target.getMonth(), target.getDate(), 9);
    openEditor({ start, end: new Date(start.getTime() + 3600000), calendarId: defaultCalendar.id });
  }

  async function editEvent(occurrence: EventOccurrence, duplicate = false) {
    if (opening) return;
    setOpening(true);
    try {
      openEditor({ occurrence, detail: await getEvent(occurrence.id), duplicate });
    } catch (failure) {
      toast.error(calendarApiError(failure, 'Could not open the event.'));
    } finally {
      setOpening(false);
    }
  }

  async function moveEvent(occurrence: EventOccurrence, start: Date, end: Date, allDay: boolean, revert: () => void) {
    const single = Boolean(occurrence.recurring && occurrence.recurrence_id);
    const place = (from: Date, to: Date, wholeDays: boolean) => {
      // An all-day event reports its calendar's zone, which says nothing about a time it is dropped on.
      const timezone = (occurrence.all_day && !wholeDays ? '' : occurrence.timezone) || localTimezone();
      return updateEvent(occurrence.id, {
        all_day: wholeDays,
        timezone,
        start_local: wholeDays ? dayKey(from) : wallTimeInZone(from, timezone),
        end_local: wholeDays ? dayKey(to) : wallTimeInZone(to, timezone),
        scope: single ? 'occurrence' : 'series',
        recurrence_id: occurrence.recurrence_id,
      });
    };
    try {
      await place(start, end, allDay);
      toast.success(single ? 'Moved this event only' : 'Event moved', {
        action: {
          label: 'Undo',
          onClick: () => {
            place(occurrenceStart(occurrence), occurrenceEnd(occurrence), occurrence.all_day)
              .catch((failure) => toast.error(calendarApiError(failure, 'Could not undo the move.')))
              .finally(changed);
          },
        },
      });
      changed();
    } catch (failure) {
      revert();
      toast.error(calendarApiError(failure, 'Could not move the event.'));
    }
  }

  async function removeEvent(occurrence: EventOccurrence, scope: EditScope) {
    setDeleting(null);
    closeOverlay();
    const whole = scope === 'series';
    try {
      // Kept so that deleting can be undone by putting the same event back.
      const backup = whole ? await exportEventBlob(occurrence.id).catch(() => null) : null;
      store.mutate((items) =>
        items.filter((item) => (whole ? item.id !== occurrence.id : occurrenceKey(item) !== occurrenceKey(occurrence))),
      );
      await deleteEvent(occurrence.id, scope, whole ? '' : occurrence.recurrence_id);
      toast.success(scope === 'occurrence' ? 'Deleted this event only' : 'Event deleted', {
        action: backup
          ? { label: 'Undo', onClick: () => void restoreEvent(occurrence.calendar_id, backup) }
          : undefined,
      });
    } catch (failure) {
      toast.error(calendarApiError(failure, 'Could not delete the event.'));
    }
    changed();
  }

  async function restoreEvent(calendarId: string, backup: Blob) {
    try {
      const result = await importICS(calendarId, backup);
      if (!result.imported) throw new Error(result.errors[0] || 'Could not restore the event.');
      toast.success('Event restored');
    } catch (failure) {
      toast.error(calendarApiError(failure, 'Could not restore the event.'));
    }
    changed();
  }

  function requestDelete(occurrence: EventOccurrence) {
    if (occurrence.recurring && occurrence.recurrence_id) {
      closeOverlay();
      setDeleting(occurrence);
    } else void removeEvent(occurrence, 'series');
  }

  async function exportEvent(occurrence: EventOccurrence) {
    try {
      triggerDownload(await exportEventBlob(occurrence.id), `${occurrence.title.replace(/[\\/:*?"<>|]/g, '-')}.ics`);
    } catch (failure) {
      toast.error(calendarApiError(failure, 'Could not export the event.'));
    }
  }

  /** Applies a change on screen first, then puts it back if the server refuses it. */
  async function changeCalendars(
    apply: (calendar: CalendarItem) => CalendarItem,
    save: () => Promise<unknown>,
    fallback: string,
  ) {
    const before = calendars;
    setCalendars((current) => current?.map(apply) ?? null);
    try {
      await save();
    } catch (failure) {
      setCalendars(before);
      toast.error(calendarApiError(failure, fallback));
    }
    // Hidden calendars are left out by the server, so ones shown again need their events fetched.
    refresh();
  }

  const sidebar: CalendarSidebarProps = {
    calendars: calendars ?? [],
    month: pickerMonth,
    onMonthChange: setPickerMonth,
    cursor,
    range: view === 'week' ? range : undefined,
    weekStart,
    weekNumbers: prefs.weekNumbers,
    markers,
    onSelectDay: (day) => {
      setDrawer(false);
      if (view === 'month' || view === 'year') openDay(day);
      else {
        closeOverlay();
        setCursor(day);
      }
    },
    onToggle: (calendar) =>
      void changeCalendars(
        (item) => (item.id === calendar.id ? { ...item, hidden: !calendar.hidden } : item),
        () => updateCalendarPreference(calendar.id, { hidden: !calendar.hidden }),
        'Could not update calendar visibility.',
      ),
    onShowOnly: (calendar) =>
      void changeCalendars(
        (item) => ({ ...item, hidden: item.id !== calendar.id }),
        () =>
          Promise.all(
            (calendars ?? [])
              .filter((item) => item.hidden !== (item.id !== calendar.id))
              .map((item) => updateCalendarPreference(item.id, { hidden: item.id !== calendar.id })),
          ),
        'Could not update calendar visibility.',
      ),
    onColor: (calendar, color) =>
      void changeCalendars(
        (item) => (item.id === calendar.id ? { ...item, effective_color: color } : item),
        async () => {
          // The owner's color is what everyone sees; on a shared calendar the choice is personal.
          if (calendar.is_owner) {
            await updateCalendar(calendar.id, { color });
            await updateCalendarPreference(calendar.id, { color_override: '' });
          } else await updateCalendarPreference(calendar.id, { color_override: color });
        },
        'Could not change the color.',
      ),
    onEdit: (calendar) => setPanel({ kind: 'calendar', calendar }),
    onShare: (calendar) => setPanel({ kind: 'share', calendar }),
    onExport: (calendar) =>
      void exportCalendarBlob(calendar.id)
        .then((blob) => triggerDownload(blob, `${calendar.uri_name || 'calendar'}.ics`))
        .catch((failure) => toast.error(calendarApiError(failure, 'Could not export the calendar.'))),
    onDelete: setDeletingCalendar,
    onNewCalendar: () => setPanel({ kind: 'calendar', calendar: null }),
    onImport: () => setPanel({ kind: 'import', file: null }),
    onConnect: () => setPanel({ kind: 'connect' }),
  };

  function toggleSidebar() {
    if (compact) setDrawer(true);
    else setPrefs({ sidebar: !prefs.sidebar });
  }

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.metaKey || event.ctrlKey || event.altKey || event.defaultPrevented) return;
      const target = event.target as HTMLElement | null;
      if (target?.closest('input, textarea, select, [contenteditable="true"]')) return;
      if (!calendars || document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]')) return;
      const actions: Record<string, () => void> = {
        t: goToday,
        d: () => setView('day'),
        w: () => setView('week'),
        m: () => setView('month'),
        y: () => setView('year'),
        a: () => setView('agenda'),
        n: () => newEvent(),
        s: toggleSidebar,
        '/': () => setPanel({ kind: 'search' }),
        '?': () => setPanel({ kind: 'shortcuts' }),
        arrowleft: () => move(-1),
        arrowright: () => move(1),
      };
      const action = actions[event.key.toLowerCase()];
      if (!action) return;
      event.preventDefault();
      action();
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  });

  if (!calendars)
    return error ? (
      <div className="calendar-empty">
        <CalendarX2 size={34} />
        <h3>Could not load your calendar</h3>
        <p>{error}</p>
        <Button variant="outline" size="sm" onClick={reload}>
          <RefreshCw /> Try again
        </Button>
      </div>
    ) : (
      <div className="calendar-loading" aria-busy="true" aria-label="Loading your calendar" />
    );

  const eventDetails = overlay?.kind === 'event' && (
    <EventDetails
      occurrence={overlay.occurrence}
      timeFormat={timeFormat}
      opening={opening}
      onClose={closeOverlay}
      onEdit={() => void editEvent(overlay.occurrence)}
      onDuplicate={() => void editEvent(overlay.occurrence, true)}
      onExport={() => void exportEvent(overlay.occurrence)}
      onDelete={() => requestDelete(overlay.occurrence)}
    />
  );
  const dayEvents = phone && view === 'month' ? (groupByDay(events, range).get(dayKey(cursor)) ?? []) : [];

  return (
    <div
      className="calendar-page"
      onDragOver={(event) => {
        if (!event.dataTransfer.types.includes('Files')) return;
        event.preventDefault();
        setDropping(true);
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node)) setDropping(false);
      }}
      onDrop={(event) => {
        setDropping(false);
        if (event.defaultPrevented || !event.dataTransfer.files.length) return;
        event.preventDefault();
        setPanel({ kind: 'import', file: event.dataTransfer.files[0] });
      }}
    >
      {!compact && prefs.sidebar && (
        <aside className="calendar-sidebar" aria-label="Calendars">
          <CalendarSidebar {...sidebar} />
        </aside>
      )}
      {compact && (
        <Sheet open={drawer} onOpenChange={setDrawer}>
          <SheetContent side="left" className="w-[min(300px,88vw)] gap-0 p-0" aria-describedby={undefined}>
            <SheetTitle className="calendar-drawer-title">Calendars</SheetTitle>
            <CalendarSidebar {...sidebar} />
          </SheetContent>
        </Sheet>
      )}

      <section className="calendar-main">
        <header className="calendar-toolbar">
          <button
            type="button"
            className="icon-btn size-9"
            aria-label={!compact && prefs.sidebar ? 'Hide calendars' : 'Show calendars'}
            aria-expanded={compact ? drawer : prefs.sidebar}
            onClick={toggleSidebar}
          >
            <PanelLeft size={18} />
          </button>
          <h1 aria-live="polite">{viewTitle(view, cursor, weekStart)}</h1>
          <div className="calendar-steps">
            <button type="button" className="icon-btn size-9" aria-label="Previous" onClick={() => move(-1)}>
              <ChevronLeft size={19} />
            </button>
            <button type="button" className="calendar-today" onClick={goToday}>
              Today
            </button>
            <button type="button" className="icon-btn size-9" aria-label="Next" onClick={() => move(1)}>
              <ChevronRight size={19} />
            </button>
          </div>
          <span className={cn('calendar-progress', main.loading && 'active')} role="status" aria-label={main.loading ? 'Loading events' : undefined} />
          <div className="calendar-toolbar-end">
            <button
              type="button"
              className="icon-btn size-9"
              aria-label="Search events"
              title="Search events"
              onClick={() => setPanel({ kind: 'search' })}
            >
              <Search size={18} />
            </button>
            <ViewOptions
              prefs={prefs}
              onChange={setPrefs}
              onRefresh={reload}
              onShortcuts={() => setPanel({ kind: 'shortcuts' })}
            />
            {compact || (narrow && prefs.sidebar) ? (
              <Choice
                label="View"
                className="calendar-view-select"
                value={view}
                onValueChange={(next) => setView(next as CalendarView)}
                options={VIEWS}
              />
            ) : (
              <div className="segmented" role="radiogroup" aria-label="View">
                {VIEWS.map((option) => (
                  <button
                    key={option.value}
                    type="button"
                    role="radio"
                    aria-checked={view === option.value}
                    onClick={() => setView(option.value)}
                  >
                    {option.label}
                  </button>
                ))}
              </div>
            )}
            <Button className="calendar-new h-9" aria-label="New event" disabled={!defaultCalendar} onClick={() => newEvent()}>
              <Plus /> <span>New event</span>
            </Button>
          </div>
        </header>

        <div
          className="calendar-content"
          ref={content}
          onPointerDownCapture={() => {
            dismissing.current = overlayOpen;
            // The grid claims pointer events, so the popover never hears about an outside click.
            if (overlayOpen) closeOverlay();
          }}
        >
          {view === 'agenda' ? (
            <AgendaView
              range={range}
              events={events}
              timeFormat={timeFormat}
              dimPast={prefs.dimPast}
              ready={main.ready}
              onOpen={openEvent}
              onCreate={newEvent}
              onOpenDay={openDay}
            />
          ) : view === 'year' ? (
            <YearView
              range={range}
              events={events}
              weekStart={weekStart}
              onOpenDay={openDay}
              onOpenMonth={(month) => {
                setCursor(month);
                setView('month');
              }}
            />
          ) : phone && view === 'month' ? (
            <div className="phone-month">
              <MonthPicker
                className="month-picker-large"
                hideHeader
                month={cursor}
                onMonthChange={setCursor}
                selected={cursor}
                weekStart={weekStart}
                markers={markers}
                onSelect={setCursor}
              />
              <div className="phone-day">
                <h2>{formatDayLabel(cursor)}</h2>
                {dayEvents.map((occurrence) => (
                  <AgendaRow
                    key={occurrenceKey(occurrence)}
                    occurrence={occurrence}
                    day={cursor}
                    timeFormat={timeFormat}
                    dimPast={prefs.dimPast}
                    onOpen={openEvent}
                  />
                ))}
                {!dayEvents.length && main.ready && (
                  <button type="button" className="agenda-free" onClick={() => newEvent(cursor)}>
                    Nothing planned. Add an event
                  </button>
                )}
              </div>
            </div>
          ) : (
            <CalendarGrid
              ref={grid}
              view={view}
              cursor={cursor}
              events={events}
              prefs={prefs}
              onOpenEvent={openEvent}
              onSelectRange={selectRange}
              onMoveEvent={moveEvent}
              onOpenDay={openDay}
              onInteract={closeOverlay}
            />
          )}
        </div>
      </section>

      {dropping && (
        <div className="calendar-drop">
          <FileUp size={40} />
          <h2>Drop an .ics file to import it</h2>
        </div>
      )}

      {phone ? (
        <Sheet open={overlayOpen && overlay?.kind === 'event'} onOpenChange={(open) => !open && closeOverlay()}>
          <SheetContent side="bottom" className="event-sheet gap-0" showCloseButton={false} aria-describedby={undefined}>
            <SheetTitle className="sr-only">Event details</SheetTitle>
            {eventDetails}
          </SheetContent>
        </Sheet>
      ) : (
        <AnchoredPopover
          open={overlayOpen}
          onClose={closeOverlay}
          anchor={overlay?.kind === 'create' ? overlay.selection.anchor : (overlay?.anchor ?? null)}
          side={view === 'day' || view === 'agenda' ? 'bottom' : 'right'}
          label={overlay?.kind === 'create' ? 'New event' : 'Event details'}
          autoFocusContent={overlay?.kind === 'event'}
        >
          {eventDetails}
          {overlay?.kind === 'create' && (
            <QuickCreate
              key={overlay.selection.start.getTime()}
              {...overlay.selection}
              calendars={calendars}
              calendarId={defaultCalendar?.id ?? ''}
              prefs={prefs}
              onClose={closeOverlay}
              onCreated={() => {
                closeOverlay();
                changed();
              }}
              onMore={openEditor}
            />
          )}
        </AnchoredPopover>
      )}

      {editor && (
        <EventEditor
          key={editor.id}
          open={editorOpen}
          onClose={() => setEditorOpen(false)}
          calendars={calendars}
          initial={editor.initial}
          prefs={prefs}
          onSaved={(start) => {
            if (start < range.start || start >= range.end) setCursor(startOfDay(start));
            changed();
          }}
          onDelete={requestDelete}
        />
      )}
      <CalendarFormDialog
        open={panel?.kind === 'calendar'}
        onOpenChange={() => setPanel(null)}
        calendar={panel?.kind === 'calendar' ? panel.calendar : null}
        onSaved={reload}
      />
      <ShareCalendarDialog
        open={panel?.kind === 'share'}
        onOpenChange={() => setPanel(null)}
        calendar={panel?.kind === 'share' ? panel.calendar : null}
      />
      <ImportCalendarDialog
        open={panel?.kind === 'import'}
        onOpenChange={() => setPanel(null)}
        calendars={calendars}
        initialFile={panel?.kind === 'import' ? panel.file : null}
        onImported={changed}
      />
      <EventSearch
        open={panel?.kind === 'search'}
        onClose={() => setPanel(null)}
        timeFormat={timeFormat}
        onPick={(occurrence) => {
          setPanel(null);
          setCursor(startOfDay(occurrenceStart(occurrence)));
          if (view === 'year') setPrefs({ view: 'day' });
          setFound(occurrence);
        }}
      />
      <ShortcutsDialog open={panel?.kind === 'shortcuts'} onClose={() => setPanel(null)} />
      <ConnectDialog
        open={panel?.kind === 'connect'}
        onClose={() => setPanel(null)}
        onManage={() => go('settings', 'devices')}
      />
      <DeleteSeriesDialog
        occurrence={deleting}
        onClose={() => setDeleting(null)}
        onDelete={(occurrence, scope) => void removeEvent(occurrence, scope)}
      />
      <DeleteCalendarDialog
        calendar={deletingCalendar}
        onClose={() => setDeletingCalendar(null)}
        onDelete={async (calendar) => {
          try {
            await deleteCalendar(calendar.id);
            toast.success('Calendar deleted');
            setDeletingCalendar(null);
            reload();
          } catch (failure) {
            toast.error(calendarApiError(failure, 'Could not delete the calendar.'));
          }
        }}
      />
    </div>
  );
}
