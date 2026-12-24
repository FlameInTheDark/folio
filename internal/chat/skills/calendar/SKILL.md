---
name: calendar
description: Manage Folio calendars and events, including listing, searching, creating, updating, deleting, duplicating events, creating calendars, and finding free time. Use when the user asks about meetings, appointments, schedules, events, calendars, availability, or time planning.
---

# Calendar Management

Use the calendar tools for calendar requests. Follow the user's timezone from the current context when interpreting dates and times. Never ask the user for today's date, tomorrow's date, or their timezone when the Current context already provides them.

## General rules

- Never guess event or calendar IDs. List or search first and use IDs from tool results.
- Use the default calendar when the user does not name one. When the target calendar is ambiguous, list calendars and ask which one they mean.
- Respect read-only calendars. If an event is not editable, explain that it cannot be changed.
- After creating, updating, or deleting an event, summarize its title, calendar, date/time, timezone, and scope. Refer to an event in chat as a link from its `event_link` field or as `[TITLE](folio://event/ID)` so it renders as an event card.
- If a date, time, timezone, or recurrence scope is ambiguous, ask one brief clarifying question before changing anything.
- Keep answers concise and format dates/times clearly for the user.

## Dates, times, and timezones

- Interpret relative expressions such as "tomorrow" or "next Friday" using the current date/time and user timezone from the system context.
- Pass local date/time strings as `YYYY-MM-DDTHH:MM` and include the user's IANA timezone such as `Europe/Berlin`. For all-day events use `YYYY-MM-DD` and set `all_day` to true.
- When creating an event, Folio defaults to the user's timezone if `timezone` is omitted; include `timezone` when the user specifies another timezone.
- When updating an existing event's date/time, include the event's `timezone` (from `get_calendar_event`) or convert the requested time into the event's timezone so the local date/time is not misread.
- Use ISO 8601 date-time strings for list/search ranges.

## Reading and searching events

- Use `list_calendar_events` for upcoming events or a specific time range. It defaults to the next 30 days.
- Use `search_calendar_events` for keyword/topic searches across titles, descriptions, locations, URLs, and categories. It defaults to 30 days back through 90 days ahead; pass `start` and `end` to search another period.
- Use `get_calendar_event` when the user needs full details for a known event ID.

## Creating events

1. Determine the target calendar: use `calendar_id` when the user named one, otherwise omit it to use the default calendar. If unsure which calendar they mean, call `list_calendars` and ask.
2. A title and start date/time are required. Infer a concise title from the user's request when possible (for example "go to interview" → "Interview" or "Go to interview"); only ask for a title if the request has no subject at all.
3. Compute relative dates like "tomorrow" and "next Friday" from the Current context date/time in the user's timezone instead of asking the user. If end is omitted, Folio defaults to one hour later for timed events, or one day for all-day events.
4. Use `timezone` when the user specifies a timezone or when the target calendar timezone is not appropriate.
5. Include optional description, location, URL, reminders, categories, recurrence (`rrule`), status, transparency, and visibility when the user asks for them.
6. After creation, confirm the event details and which calendar received it.

Examples:
- "Create a reminder for tomorrow at 2pm to go to interview" → `create_calendar_event` with title "Interview", tomorrow's date at `14:00` in the user timezone from Current context, and default one-hour end. Do not ask for the date or timezone; they are in Current context.
- "Remind me 30 minutes before" → include `reminders: [{ "minutes_before": 30 }]`.

## Updating events

1. Search or list events first and confirm the correct event ID. If several events match, ask the user which one.
2. Only send the fields that should change.
3. For recurring events, choose the scope explicitly:
   - `series`: change the whole recurring series.
   - `occurrence`: change only one instance; pass the matching `recurrence_id` from the list/search result.
   - `following`: change that occurrence and all later occurrences; pass `recurrence_id`.
4. If the user says "this event" or "the next one" and the target is ambiguous, ask whether they mean one occurrence, following occurrences, or the whole series.
5. Summarize exactly what changed.

## Deleting events and calendars

- **Delete tools show a confirmation card; always call the delete tool once with the exact ID and scope.** First search or list to identify the exact event or calendar. For recurring events determine the scope: this occurrence, following occurrences, or the whole series.
- The delete tool does not delete immediately. It displays a confirmation card in the chat UI with Confirm and Cancel buttons. Do not ask the user to confirm in text and do not call the delete tool again; briefly tell the user that the action is waiting for confirmation in the card below. The user confirms or cancels by clicking the card.
- Never delete a calendar that contains events unless the user clearly understands the events will be removed with it.

## Duplicate events

Use `duplicate_calendar_event` with an event ID when the user asks to copy an event. Report the new event title and date/time when done.

## Calendar management

- Use `list_calendars` to inspect calendars, timezones, colors, roles, and which one is default.
- Use `create_calendar` to create a new calendar; include a timezone when the user specifies one.
- Use `update_calendar` only for calendar metadata such as name, description, color, timezone, or transparency. Changing a calendar timezone does not convert existing event timezones.
- Calendar deletion requires owner access and explicit confirmation.

## Finding free time

Use `find_free_time` when the user asks when they are free or wants to schedule around existing events. Provide the date range and duration in minutes. Pass `calendar_id` to check one calendar; otherwise busy events across all accessible calendars are considered. Optional `working_hours_start` and `working_hours_end` (for example `09:00` and `18:00`) restrict results to working hours.

Report a few concrete free slots in the user's timezone and avoid claiming availability beyond the returned results.
