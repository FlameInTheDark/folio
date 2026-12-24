import axios from 'axios';

const client = axios.create({ baseURL: '/api/v1', withCredentials: true });

export type AccessRole = 'owner' | 'editor' | 'viewer';

export interface CalendarItem {
  id: string;
  owner_id: string;
  uri_name: string;
  name: string;
  description: string;
  color: string;
  effective_color: string;
  timezone: string;
  transparent: boolean;
  is_default: boolean;
  role: AccessRole;
  is_owner: boolean;
  hidden: boolean;
  position: number;
  owner_name: string;
  owner_email: string;
  created_at: string;
  updated_at: string;
}

export interface ShareItem {
  id: string;
  calendar_id: string;
  user_id: string;
  user_name: string;
  user_email: string;
  user_avatar?: string;
  role: 'viewer' | 'editor';
  created_at: string;
  updated_at: string;
}

export interface ShareCandidate {
  id: string;
  name: string;
  email: string;
  avatar?: string;
}

export interface Reminder {
  minutes_before: number;
}

export interface EventOccurrence {
  id: string;
  calendar_id: string;
  calendar_name: string;
  calendar_color: string;
  title: string;
  description: string;
  location: string;
  url: string;
  status: 'CONFIRMED' | 'TENTATIVE' | 'CANCELLED';
  transparency: 'OPAQUE' | 'TRANSPARENT';
  categories: string[];
  reminders: Reminder[];
  start: string;
  end: string;
  all_day: boolean;
  timezone: string;
  recurring: boolean;
  recurrence_id?: string;
  editable: boolean;
}

export interface EventDetail {
  id: string;
  calendar_id: string;
  resource_name: string;
  uid: string;
  etag: string;
  title: string;
  description: string;
  location: string;
  url: string;
  status: 'CONFIRMED' | 'TENTATIVE' | 'CANCELLED';
  transparency: 'OPAQUE' | 'TRANSPARENT';
  visibility: 'PUBLIC' | 'PRIVATE';
  categories: string[];
  reminders: Reminder[];
  start: string;
  end: string;
  start_local: string;
  end_local: string;
  timezone: string;
  all_day: boolean;
  recurring: boolean;
  rrule: string;
  updated_at: string;
}

export interface EventPayload {
  calendar_id?: string;
  title?: string;
  description?: string;
  location?: string;
  url?: string;
  status?: string;
  transparency?: string;
  visibility?: string;
  categories?: string[];
  reminders?: Reminder[];
  start_local?: string;
  end_local?: string;
  timezone?: string;
  all_day?: boolean;
  rrule?: string;
  scope?: 'series' | 'occurrence' | 'following';
  recurrence_id?: string;
}

export interface ImportResult {
  imported: number;
  skipped: number;
  errors: string[];
}

export interface CalendarStatus {
  enabled: boolean;
  caldav_url: string;
  base_url: string;
}

export const CALENDAR_PALETTE = [
  '#c43e0c',
  '#2563eb',
  '#059669',
  '#7c3aed',
  '#db2777',
  '#d97706',
  '#0891b2',
  '#4f46e5',
];

export function calendarApiError(error: unknown, fallback: string): string {
  if (typeof error === 'object' && error !== null && 'response' in error) {
    const data = (error as { response?: { data?: unknown } }).response?.data;
    if (typeof data === 'object' && data !== null) {
      const record = data as { error?: unknown; Error?: unknown };
      const message = record.error ?? record.Error;
      if (typeof message === 'string' && message.trim()) return message;
    }
  }
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

export async function getCalendarStatus(): Promise<CalendarStatus> {
  return (await client.get<CalendarStatus>('/calendar/status')).data;
}

export async function listCalendars(): Promise<CalendarItem[]> {
  return (await client.get<{ items: CalendarItem[] }>('/calendars')).data.items ?? [];
}

export async function createCalendar(payload: {
  name: string;
  description?: string;
  color?: string;
  timezone?: string;
  transparent?: boolean;
}): Promise<CalendarItem> {
  return (await client.post<CalendarItem>('/calendars', payload)).data;
}

export async function updateCalendar(
  id: string,
  payload: { name?: string; description?: string; color?: string; timezone?: string; transparent?: boolean },
): Promise<CalendarItem> {
  return (await client.patch<CalendarItem>(`/calendars/${id}`, payload)).data;
}

export async function deleteCalendar(id: string): Promise<void> {
  await client.delete(`/calendars/${id}`);
}

export async function updateCalendarPreference(
  id: string,
  payload: { hidden?: boolean; color_override?: string; position?: number },
): Promise<CalendarItem> {
  return (await client.patch<CalendarItem>(`/calendars/${id}/preferences`, payload)).data;
}

export async function listShares(id: string): Promise<ShareItem[]> {
  return (await client.get<{ items: ShareItem[] }>(`/calendars/${id}/shares`)).data.items ?? [];
}

export async function searchShareCandidates(id: string, query: string): Promise<ShareCandidate[]> {
  return (
    await client.get<{ items: ShareCandidate[] }>('/calendars/share-candidates', {
      params: { calendar_id: id, query },
    })
  ).data.items ?? [];
}

export async function createShare(id: string, email: string, role: string): Promise<ShareItem> {
  return (await client.post<ShareItem>(`/calendars/${id}/shares`, { email, role })).data;
}

export async function updateShare(id: string, shareId: string, role: string): Promise<ShareItem> {
  return (await client.patch<ShareItem>(`/calendars/${id}/shares/${shareId}`, { role })).data;
}

export async function deleteShare(id: string, shareId: string): Promise<void> {
  await client.delete(`/calendars/${id}/shares/${shareId}`);
}

export async function exportCalendarBlob(id: string): Promise<Blob> {
  return (await client.get(`/calendars/${id}/export`, { responseType: 'blob' })).data as Blob;
}

export async function listEvents(start: string, end: string, calendarIds: string[]): Promise<EventOccurrence[]> {
  const params: Record<string, string> = { start, end };
  if (calendarIds.length > 0) params.calendar_ids = calendarIds.join(',');
  return (await client.get<{ items: EventOccurrence[] }>('/calendar/events', { params })).data.items ?? [];
}

export async function getEvent(id: string): Promise<EventDetail> {
  return (await client.get<EventDetail>(`/calendar/events/${id}`)).data;
}

/** Turns an event detail response into the occurrence shape the calendar UI renders. */
export function occurrenceFromDetail(
  detail: EventDetail,
  calendar?: Pick<CalendarItem, 'name' | 'effective_color' | 'role'>,
): EventOccurrence {
  return {
    id: detail.id,
    calendar_id: detail.calendar_id,
    calendar_name: calendar?.name ?? '',
    calendar_color: calendar?.effective_color ?? '',
    title: detail.title,
    description: detail.description,
    location: detail.location,
    url: detail.url,
    status: detail.status,
    transparency: detail.transparency,
    categories: detail.categories ?? [],
    reminders: detail.reminders ?? [],
    start: detail.start,
    end: detail.end,
    all_day: detail.all_day,
    timezone: detail.timezone,
    recurring: detail.recurring,
    editable: calendar ? canWrite(calendar) : false,
  };
}

export async function createEvent(payload: EventPayload): Promise<EventDetail> {
  return (await client.post<EventDetail>('/calendar/events', payload)).data;
}

export async function updateEvent(id: string, payload: EventPayload): Promise<EventDetail> {
  return (await client.patch<EventDetail>(`/calendar/events/${id}`, payload)).data;
}

export async function deleteEvent(id: string, scope = 'series', recurrenceId = ''): Promise<void> {
  await client.delete(`/calendar/events/${id}`, { params: { scope, recurrence_id: recurrenceId || undefined } });
}

export async function duplicateEvent(id: string): Promise<EventDetail> {
  return (await client.post<EventDetail>(`/calendar/events/${id}/duplicate`)).data;
}

export async function exportEventBlob(id: string): Promise<Blob> {
  return (await client.get(`/calendar/events/${id}/ics`, { responseType: 'blob' })).data as Blob;
}

export async function importICS(calendarId: string, data: Blob | string): Promise<ImportResult> {
  return (
    await client.post<ImportResult>('/calendar/import', data, {
      params: { calendar_id: calendarId },
      headers: { 'Content-Type': 'text/calendar' },
    })
  ).data;
}

export function triggerDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function localTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

export function allTimezones(): string[] {
  try {
    const intl = Intl as unknown as { supportedValuesOf?: (key: string) => string[] };
    const values = intl.supportedValuesOf?.('timeZone');
    if (values && values.length) return values;
  } catch {
    // fall through
  }
  return [localTimezone(), 'UTC'];
}

export function parseEventDate(value: string, allDay: boolean): Date | null {
  if (!value) return null;
  if (allDay) {
    const parts = value.slice(0, 10).split('-').map(Number);
    if (parts.length !== 3 || parts.some(Number.isNaN)) return null;
    return new Date(parts[0], parts[1] - 1, parts[2]);
  }
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

export function canWrite(calendar: Pick<CalendarItem, 'role'>): boolean {
  return calendar.role === 'owner' || calendar.role === 'editor';
}

const MEETING_HOSTS = /https?:\/\/[^\s<>"]*(?:meet\.google\.com|zoom\.us|teams\.microsoft\.com|teams\.live\.com|webex\.com|whereby\.com|meet\.jit\.si)[^\s<>"]*/i;

export function meetingLink(event: Pick<EventOccurrence, 'url' | 'location' | 'description'>): string {
  return [event.url, event.location, event.description].join('\n').match(MEETING_HOSTS)?.[0] ?? '';
}

export const CALENDAR_CHANGED = 'folio:calendar-changed';

/** Lets listeners outside the calendar page, such as reminders, pick up a change. */
export function announceCalendarChange() {
  window.dispatchEvent(new Event(CALENDAR_CHANGED));
}
