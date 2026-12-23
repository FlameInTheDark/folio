import { useState, type FormEvent } from 'react';
import { CalendarDays, Clock3, X } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { calendarApiError, canWrite, createEvent, localTimezone, type CalendarItem } from '@/lib/calendar';
import { addDays, dayKey, formatDayLabel, formatTimeRange, isSameDay, timeKey } from '@/lib/calendar-dates';
import type { CalendarPreferences } from '@/lib/calendar-preferences';
import type { EventEditorInitial } from './event-dialog';

export function QuickCreate({
  start,
  end,
  allDay,
  calendars,
  calendarId: defaultCalendarId,
  prefs,
  onClose,
  onCreated,
  onMore,
}: {
  start: Date;
  end: Date;
  allDay: boolean;
  calendars: CalendarItem[];
  calendarId: string;
  prefs: CalendarPreferences;
  onClose: () => void;
  onCreated: () => void;
  onMore: (initial: EventEditorInitial) => void;
}) {
  const [title, setTitle] = useState('');
  const [calendarId, setCalendarId] = useState(defaultCalendarId);
  const [saving, setSaving] = useState(false);
  const last = allDay ? addDays(end, -1) : end;
  const when = isSameDay(start, last)
    ? `${formatDayLabel(start)}${allDay ? '' : `, ${formatTimeRange(start, end, prefs.timeFormat)}`}`
    : `${formatDayLabel(start)} – ${formatDayLabel(last)}`;

  async function save(event: FormEvent) {
    event.preventDefault();
    if (!title.trim() || saving) return;
    setSaving(true);
    try {
      await createEvent({
        calendar_id: calendarId,
        title: title.trim(),
        all_day: allDay,
        timezone: localTimezone(),
        start_local: allDay ? dayKey(start) : `${dayKey(start)}T${timeKey(start)}`,
        end_local: allDay ? dayKey(end) : `${dayKey(end)}T${timeKey(end)}`,
      });
      toast.success('Event created');
      onCreated();
    } catch (error) {
      toast.error(calendarApiError(error, 'Could not create the event.'));
      setSaving(false);
    }
  }

  return (
    <form className="quick-create" onSubmit={save}>
      <div className="flex items-center gap-2">
        <input
          className="quick-create-title"
          value={title}
          onChange={(event) => setTitle(event.target.value)}
          placeholder="Add a title"
          aria-label="Event title"
          autoFocus
        />
        <button type="button" className="icon-btn" aria-label="Close" onClick={onClose}>
          <X size={17} />
        </button>
      </div>
      <div className="quick-create-row">
        <Clock3 size={16} />
        <span>{when}</span>
        {allDay && (
          <button
            type="button"
            className="text-btn ml-auto text-[13px]"
            onClick={() => {
              const from = new Date(start.getFullYear(), start.getMonth(), start.getDate(), 9);
              onMore({ title, calendarId, start: from, end: new Date(from.getTime() + 3600000), allDay: false });
            }}
          >
            Set a time
          </button>
        )}
      </div>
      <div className="quick-create-row">
        <CalendarDays size={16} />
        <Select value={calendarId} onValueChange={setCalendarId}>
          <SelectTrigger size="sm" className="min-w-0 flex-1 shadow-none" aria-label="Calendar">
            <SelectValue />
          </SelectTrigger>
          <SelectContent position="popper">
            {calendars.filter(canWrite).map((calendar) => (
              <SelectItem key={calendar.id} value={calendar.id}>
                <span className="flex items-center gap-2">
                  <span className="size-2.5 rounded-full" style={{ background: calendar.effective_color }} />
                  {calendar.name}
                </span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex justify-end gap-2 pt-1">
        <Button type="button" variant="ghost" size="sm" onClick={() => onMore({ title, calendarId, start, end, allDay })}>
          More options
        </Button>
        <Button type="submit" size="sm" disabled={!title.trim() || saving}>
          {saving ? 'Saving…' : 'Save'}
        </Button>
      </div>
    </form>
  );
}
