import { useState, type CSSProperties } from 'react';
import {
  Check,
  ChevronDown,
  Download,
  Eye,
  FileUp,
  MoreHorizontal,
  Pencil,
  Plus,
  Share2,
  Smartphone,
  Trash2,
} from 'lucide-react';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { CALENDAR_PALETTE, type CalendarItem } from '@/lib/calendar';
import type { DateRange, WeekStart } from '@/lib/calendar-dates';
import { cn } from '@/utils/cn';
import { MonthPicker } from './month-picker';

export interface CalendarSidebarProps {
  calendars: CalendarItem[];
  month: Date;
  onMonthChange: (month: Date) => void;
  cursor: Date;
  range?: DateRange;
  weekStart: WeekStart;
  weekNumbers: boolean;
  markers: Map<string, string[]>;
  onSelectDay: (day: Date) => void;
  onToggle: (calendar: CalendarItem) => void;
  onShowOnly: (calendar: CalendarItem) => void;
  onColor: (calendar: CalendarItem, color: string) => void;
  onEdit: (calendar: CalendarItem) => void;
  onShare: (calendar: CalendarItem) => void;
  onExport: (calendar: CalendarItem) => void;
  onDelete: (calendar: CalendarItem) => void;
  onNewCalendar: () => void;
  onImport: () => void;
  onConnect: () => void;
}

function CalendarRow({ calendar, ...actions }: { calendar: CalendarItem } & CalendarSidebarProps) {
  return (
    <div className={cn('calendar-row', calendar.hidden && 'is-hidden')}>
      <button
        type="button"
        role="checkbox"
        aria-checked={!calendar.hidden}
        className="calendar-row-toggle"
        onClick={() => actions.onToggle(calendar)}
      >
        <span className="calendar-row-check" style={{ '--calendar-color': calendar.effective_color } as CSSProperties}>
          {!calendar.hidden && <Check size={11} strokeWidth={3.5} />}
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate">{calendar.name}</span>
          {!calendar.is_owner && (
            <span className="block truncate text-[11.5px] text-muted-foreground">
              {calendar.owner_name || calendar.owner_email}
              {calendar.role === 'viewer' && ' · View only'}
            </span>
          )}
        </span>
      </button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button type="button" className="calendar-row-menu" aria-label={`Options for ${calendar.name}`}>
            <MoreHorizontal size={16} />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-52">
          <div className="calendar-palette" role="group" aria-label="Calendar color">
            {CALENDAR_PALETTE.map((color) => (
              <DropdownMenuItem
                key={color}
                className="calendar-swatch"
                aria-label={`Use color ${color}`}
                style={{ background: color }}
                onSelect={() => actions.onColor(calendar, color)}
              >
                {calendar.effective_color.toLowerCase() === color && <Check size={13} strokeWidth={3} />}
              </DropdownMenuItem>
            ))}
          </div>
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => actions.onShowOnly(calendar)}>
            <Eye /> Show only this
          </DropdownMenuItem>
          {calendar.is_owner && (
            <>
              <DropdownMenuItem onSelect={() => actions.onEdit(calendar)}>
                <Pencil /> Edit
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => actions.onShare(calendar)}>
                <Share2 /> Share
              </DropdownMenuItem>
            </>
          )}
          <DropdownMenuItem onSelect={() => actions.onExport(calendar)}>
            <Download /> Export
          </DropdownMenuItem>
          {calendar.is_owner && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onSelect={() => actions.onDelete(calendar)}>
                <Trash2 /> Delete
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

function CalendarGroup({
  title,
  calendars,
  onAdd,
  ...rest
}: { title: string; onAdd?: () => void } & CalendarSidebarProps) {
  const [open, setOpen] = useState(true);
  return (
    <section className="calendar-group">
      <div className="calendar-group-title">
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
          {title}
          <ChevronDown size={14} className={cn('transition-transform', !open && '-rotate-90')} />
        </button>
        {onAdd && (
          <button type="button" className="icon-btn size-6" aria-label="New calendar" onClick={onAdd}>
            <Plus size={16} />
          </button>
        )}
      </div>
      {open &&
        calendars.map((calendar) => <CalendarRow key={calendar.id} {...rest} calendar={calendar} calendars={calendars} />)}
    </section>
  );
}

export function CalendarSidebar(props: CalendarSidebarProps) {
  const owned = props.calendars.filter((calendar) => calendar.is_owner);
  const shared = props.calendars.filter((calendar) => !calendar.is_owner);
  return (
    <div className="calendar-sidebar-inner">
      <MonthPicker
        month={props.month}
        onMonthChange={props.onMonthChange}
        selected={props.cursor}
        range={props.range}
        weekStart={props.weekStart}
        weekNumbers={props.weekNumbers}
        markers={props.markers}
        onSelect={props.onSelectDay}
      />
      <div className="calendar-sidebar-lists">
        <CalendarGroup {...props} title="My calendars" calendars={owned} onAdd={props.onNewCalendar} />
        {shared.length > 0 && <CalendarGroup {...props} title="Shared with me" calendars={shared} />}
      </div>
      <div className="calendar-sidebar-footer">
        <button type="button" onClick={props.onImport}>
          <FileUp size={16} /> Import events
        </button>
        <button type="button" onClick={props.onConnect}>
          <Smartphone size={16} /> Sync with your devices
        </button>
      </div>
    </div>
  );
}
