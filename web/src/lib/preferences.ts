import type { UserSettings } from './api/models/user-settings';
import type { Preferences } from './sample';

function themeToApi(theme: string): UserSettings['appearance'] {
  if (theme === 'Dark') return 'dark';
  if (theme === 'System') return 'system';
  return 'light';
}

function themeFromApi(theme?: string): Preferences['theme'] | undefined {
  switch (theme?.toLowerCase()) {
    case 'light':
      return 'Light';
    case 'dark':
      return 'Dark';
    case 'system':
      return 'System';
    default:
      return undefined;
  }
}

function viewToApi(view: string): UserSettings['files_view'] {
  return view === 'Grid' ? 'grid' : 'list';
}

function viewFromApi(view?: string): Preferences['view'] | undefined {
  switch (view?.toLowerCase()) {
    case 'list':
      return 'List';
    case 'grid':
      return 'Grid';
    default:
      return undefined;
  }
}

export function preferencesToUserSettings(prefs: Preferences): UserSettings {
  return {
    appearance: themeToApi(prefs.theme),
    files_view: viewToApi(prefs.view),
    recent_files: prefs.recent,
    ai: {
      include_shared_files: prefs.sharedInSearch,
      save_search_history: prefs.aiHistory,
      index_file_content: prefs.indexContent,
      generate_descriptions: prefs.generateDescriptions,
      reingest_on_update: prefs.reingestOnUpdate,
    },
    notifications: {
      enabled: prefs.notificationsEnabled,
      uploads: prefs.uploadUpdates,
      sharing_activity: prefs.shareUpdates,
      ai_indexing: prefs.indexUpdates,
      calendar_reminders: prefs.calendarReminderUpdates,
      calendar_changes: prefs.calendarChangeUpdates,
      storage_alerts: prefs.quotaUpdates,
    },
    calendar: {
      all_day_notification_time: prefs.allDayNotificationTime,
      default_timed_reminders: prefs.defaultTimedReminders,
      default_all_day_reminders: prefs.defaultAllDayReminders,
    },
  };
}

export function applyUserSettings(prefs: Preferences, settings?: UserSettings | null): Preferences {
  if (!settings) return prefs;
  const next = { ...prefs };

  const theme = themeFromApi(settings.appearance);
  if (theme) next.theme = theme;

  const view = viewFromApi(settings.files_view);
  if (view) next.view = view;

  if (typeof settings.recent_files === 'boolean') next.recent = settings.recent_files;
  if (typeof settings.ai?.include_shared_files === 'boolean') {
    next.sharedInSearch = settings.ai.include_shared_files;
  }
  if (typeof settings.ai?.save_search_history === 'boolean') {
    next.aiHistory = settings.ai.save_search_history;
  }
  if (typeof settings.ai?.index_file_content === 'boolean') {
    next.indexContent = settings.ai.index_file_content;
  }
  if (typeof settings.ai?.generate_descriptions === 'boolean') {
    next.generateDescriptions = settings.ai.generate_descriptions;
  }
  if (typeof settings.ai?.reingest_on_update === 'boolean') {
    next.reingestOnUpdate = settings.ai.reingest_on_update;
  }
  if (typeof settings.notifications?.enabled === 'boolean') {
    next.notificationsEnabled = settings.notifications.enabled;
  }
  if (typeof settings.notifications?.uploads === 'boolean') {
    next.uploadUpdates = settings.notifications.uploads;
  }
  if (typeof settings.notifications?.sharing_activity === 'boolean') {
    next.shareUpdates = settings.notifications.sharing_activity;
  }
  if (typeof settings.notifications?.ai_indexing === 'boolean') {
    next.indexUpdates = settings.notifications.ai_indexing;
  }
  if (typeof settings.notifications?.calendar_reminders === 'boolean') {
    next.calendarReminderUpdates = settings.notifications.calendar_reminders;
  }
  if (typeof settings.notifications?.calendar_changes === 'boolean') {
    next.calendarChangeUpdates = settings.notifications.calendar_changes;
  }
  if (typeof settings.notifications?.storage_alerts === 'boolean') {
    next.quotaUpdates = settings.notifications.storage_alerts;
  }
  if (settings.calendar?.all_day_notification_time) {
    next.allDayNotificationTime = settings.calendar.all_day_notification_time;
  }
  if (Array.isArray(settings.calendar?.default_timed_reminders)) {
    next.defaultTimedReminders = settings.calendar.default_timed_reminders;
  }
  if (Array.isArray(settings.calendar?.default_all_day_reminders)) {
    next.defaultAllDayReminders = settings.calendar.default_all_day_reminders;
  }

  return next;
}
