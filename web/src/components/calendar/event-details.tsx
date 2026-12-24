import { Fragment, useEffect, useState, type ReactNode } from 'react';
import {
  AlignLeft,
  Bell,
  CalendarDays,
  Clock3,
  Copy,
  Download,
  ExternalLink,
  Link2,
  LockKeyhole,
  MapPin,
  MoreHorizontal,
  Pencil,
  Repeat2,
  Tag,
  Trash2,
  Video,
  X,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { getEvent, meetingLink, type EventOccurrence } from '@/lib/calendar';
import { formatOriginalTime, formatWhen, reminderLabel, type TimeFormat } from '@/lib/calendar-dates';
import { describeRecurrence } from '@/lib/calendar-recurrence';
import './event-details.css';

function Linkified({ text }: { text: string }) {
  return text.split(/(https?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]])/g).map((part, index) =>
    index % 2 ? (
      <a key={index} href={part} target="_blank" rel="noreferrer">
        {part}
      </a>
    ) : (
      <Fragment key={index}>{part}</Fragment>
    ),
  );
}

function DetailRow({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return (
    <div className="event-detail-row">
      {icon}
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  );
}

export function EventDetails({
  occurrence,
  timeFormat,
  opening = false,
  onClose,
  onEdit,
  onDuplicate,
  onExport,
  onDelete,
  onOpenCalendar,
}: {
  occurrence: EventOccurrence;
  timeFormat: TimeFormat;
  opening?: boolean;
  onClose?: () => void;
  onEdit?: () => void;
  onDuplicate?: () => void;
  onExport?: () => void;
  onDelete?: () => void;
  onOpenCalendar?: () => void;
}) {
  const [repeats, setRepeats] = useState('');
  const call = meetingLink(occurrence);
  const originalTime = formatOriginalTime(occurrence, timeFormat);
  const { id, recurring } = occurrence;

  useEffect(() => {
    setRepeats('');
    if (!recurring) return;
    let active = true;
    getEvent(id)
      .then((detail) => {
        if (active && detail.rrule)
          setRepeats(describeRecurrence(detail.rrule, detail.start_local.slice(0, 10), detail.timezone));
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [id, recurring]);

  return (
    <div className="event-details">
      <div className="event-details-actions">
        <span className="event-details-calendar">
          <i style={{ background: occurrence.calendar_color }} />
          <span className="truncate">{occurrence.calendar_name}</span>
        </span>
        {occurrence.editable && onEdit && onDelete && (
          <>
            <button type="button" className="icon-btn" aria-label="Edit event" title="Edit" disabled={opening} onClick={onEdit}>
              <Pencil size={16} />
            </button>
            <button type="button" className="icon-btn" aria-label="Delete event" title="Delete" onClick={onDelete}>
              <Trash2 size={16} />
            </button>
          </>
        )}
        {(onDuplicate || onExport) && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button type="button" className="icon-btn" aria-label="More event actions">
                <MoreHorizontal size={17} />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {onDuplicate && (
                <DropdownMenuItem onSelect={onDuplicate}>
                  <Copy /> Duplicate
                </DropdownMenuItem>
              )}
              {onExport && (
                <DropdownMenuItem onSelect={onExport}>
                  <Download /> Export .ics
                </DropdownMenuItem>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {onClose && (
          <button type="button" className="icon-btn" aria-label="Close" onClick={onClose}>
            <X size={17} />
          </button>
        )}
      </div>

      <div className="event-details-body">
        <h2 className={occurrence.status === 'CANCELLED' ? 'line-through' : undefined}>{occurrence.title}</h2>
        {occurrence.status !== 'CONFIRMED' && (
          <span className={`event-status ${occurrence.status.toLowerCase()}`}>
            {occurrence.status === 'CANCELLED' ? 'Cancelled' : 'Tentative'}
          </span>
        )}
        {call && (
          <Button asChild size="sm" className="mt-3 w-full">
            <a href={call} target="_blank" rel="noreferrer">
              <Video /> Join video call
            </a>
          </Button>
        )}
        <div className="event-detail-rows">
          <DetailRow icon={<Clock3 size={16} />}>
            {formatWhen(occurrence, timeFormat)}
            {originalTime && <small>{originalTime}</small>}
          </DetailRow>
          {recurring && <DetailRow icon={<Repeat2 size={16} />}>{repeats || 'Repeating event'}</DetailRow>}
          {occurrence.location && occurrence.location !== call && (
            <DetailRow icon={<MapPin size={16} />}>
              <Linkified text={occurrence.location} />
            </DetailRow>
          )}
          {occurrence.url && occurrence.url !== call && (
            <DetailRow icon={<Link2 size={16} />}>
              <Linkified text={occurrence.url} />
            </DetailRow>
          )}
          {occurrence.reminders.length > 0 && (
            <DetailRow icon={<Bell size={16} />}>
              {occurrence.reminders.map((reminder) => reminderLabel(reminder.minutes_before)).join(', ')}
            </DetailRow>
          )}
          {occurrence.categories.length > 0 && (
            <DetailRow icon={<Tag size={16} />}>{occurrence.categories.join(', ')}</DetailRow>
          )}
          {occurrence.transparency === 'TRANSPARENT' && (
            <DetailRow icon={<CalendarDays size={16} />}>Shown as free</DetailRow>
          )}
          {occurrence.description && (
            <DetailRow icon={<AlignLeft size={16} />}>
              <p className="event-description">
                <Linkified text={occurrence.description} />
              </p>
            </DetailRow>
          )}
          {!occurrence.editable && occurrence.calendar_name && (
            <DetailRow icon={<LockKeyhole size={16} />}>
              <span className="text-muted-foreground">Shared with you as view only</span>
            </DetailRow>
          )}
          {onOpenCalendar && (
            <Button type="button" variant="outline" size="sm" className="w-full" onClick={onOpenCalendar}>
              <ExternalLink /> Open in Calendar
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
