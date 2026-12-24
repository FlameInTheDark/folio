import type { AdminSettings } from './admin';

export type FullSettings = {
  workspace: { name: string; contact_email: string };
  registration: { invite_only: boolean };
  storage: {
    default_quota_bytes: number;
    max_upload_bytes: number;
    trash_retention_days: number;
    versioning: boolean;
  };
  ai: {
    enabled: boolean;
    index_new_uploads_by_default: boolean;
    reingest_on_update: boolean;
    process_media: boolean;
    descriptions_enabled: boolean;
    provider_id: string;
    embedding_provider_id: string;
    chat_model: string;
    embedding_model: string;
    embedding_dimensions: number;
    ingest: {
      chunk_size: number;
      chunk_overlap: number;
      video_frames: number;
      video_audio_seconds: number;
      pdf_pages: number;
      max_media_bytes: number;
      max_text_bytes: number;
    };
    retrieval_min_score: number;
    retrieval_score_ratio: number;
  };
  security: {
    require_mfa: boolean;
    session_lifetime_hours: number;
    activity_retention_days: number;
    notification_retention_days: number;
  };
  webdav: { enabled: boolean };
  calendar: { enabled: boolean };
};

export interface SettingsSectionProps {
  draft: FullSettings;
  update: <K extends keyof FullSettings>(section: K, patch: Partial<FullSettings[K]>) => void;
}

export function normalizeSettings(raw?: AdminSettings): FullSettings {
  const ai = raw?.ai;
  const ingest = ai?.ingest;
  const storage = raw?.storage;
  return {
    workspace: {
      name: raw?.workspace?.name ?? 'My workspace',
      contact_email: raw?.workspace?.contact_email ?? 'admin@example.com',
    },
    registration: { invite_only: raw?.registration?.invite_only ?? false },
    storage: {
      default_quota_bytes: storage?.default_quota_bytes ?? 100_000_000_000,
      max_upload_bytes: storage?.max_upload_bytes ?? 500_000_000,
      trash_retention_days: storage?.trash_retention_days ?? 30,
      versioning: storage?.versioning ?? true,
    },
    ai: {
      enabled: ai?.enabled ?? true,
      index_new_uploads_by_default: ai?.index_new_uploads_by_default ?? true,
      reingest_on_update: ai?.reingest_on_update ?? false,
      process_media: ai?.process_media ?? true,
      descriptions_enabled: ai?.descriptions_enabled ?? true,
      provider_id: ai?.provider_id ?? '',
      embedding_provider_id: ai?.embedding_provider_id ?? '0',
      chat_model: ai?.chat_model ?? '',
      embedding_model: ai?.embedding_model ?? '',
      embedding_dimensions: ai?.embedding_dimensions ?? 768,
      ingest: {
        chunk_size: ingest?.chunk_size ?? 1500,
        chunk_overlap: ingest?.chunk_overlap ?? 200,
        video_frames: ingest?.video_frames ?? 4,
        video_audio_seconds: ingest?.video_audio_seconds ?? 120,
        pdf_pages: ingest?.pdf_pages ?? 10,
        max_media_bytes: ingest?.max_media_bytes ?? 50_000_000,
        max_text_bytes: ingest?.max_text_bytes ?? 2_000_000,
      },
      retrieval_min_score: ai?.retrieval_min_score ?? 0.55,
      retrieval_score_ratio: ai?.retrieval_score_ratio ?? 0.94,
    },
    security: {
      require_mfa: raw?.security?.require_mfa ?? false,
      session_lifetime_hours: raw?.security?.session_lifetime_hours ?? 720,
      activity_retention_days: raw?.security?.activity_retention_days ?? 90,
      notification_retention_days: raw?.security?.notification_retention_days ?? 90,
    },
    webdav: { enabled: raw?.webdav?.enabled ?? false },
    calendar: { enabled: raw?.calendar?.enabled ?? true },
  };
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Which pages of the admin panel hold unsaved changes. */
export function changedSections(draft: FullSettings, saved: FullSettings): string[] {
  const homes: Record<string, (keyof FullSettings)[]> = {
    general: ['workspace', 'registration', 'webdav', 'calendar'],
    storage: ['storage'],
    ai: ['ai'],
    security: ['security'],
  };
  return Object.entries(homes)
    .filter(([, keys]) => keys.some((key) => !same(draft[key], saved[key])))
    .map(([section]) => section);
}

/** Effects that reach beyond the setting itself, worth confirming before they happen. */
export function saveEffects(draft: FullSettings, saved: FullSettings): string[] {
  const effects: string[] = [];
  const { ai } = draft;
  if (!ai.enabled && saved.ai.enabled) effects.push('Members lose AI search and chat.');
  const rebuilds =
    ai.enabled &&
    (!saved.ai.enabled ||
      ai.provider_id !== saved.ai.provider_id ||
      ai.embedding_provider_id !== saved.ai.embedding_provider_id ||
      ai.embedding_model !== saved.ai.embedding_model ||
      ai.embedding_dimensions !== saved.ai.embedding_dimensions ||
      ai.descriptions_enabled !== saved.ai.descriptions_enabled ||
      !same(ai.ingest, saved.ai.ingest));
  if (rebuilds)
    effects.push('Every file is indexed again. This can take a while, and AI search is incomplete until it is done.');
  if (draft.storage.default_quota_bytes !== saved.storage.default_quota_bytes)
    effects.push('The new storage limit applies to every member, replacing the one they have.');
  if (!draft.storage.versioning && saved.storage.versioning)
    effects.push('Replacing a file from now on deletes its older versions for good.');
  if (draft.storage.trash_retention_days < saved.storage.trash_retention_days)
    effects.push(`Anything in Trash for more than ${draft.storage.trash_retention_days} days is deleted for good.`);
  if (draft.security.require_mfa && !saved.security.require_mfa)
    effects.push('Members without two-step verification cannot do anything until they set it up.');
  if (draft.security.session_lifetime_hours < saved.security.session_lifetime_hours)
    effects.push('Members who signed in longer ago than the new limit are signed out.');
  if (draft.security.activity_retention_days < saved.security.activity_retention_days)
    effects.push(`Activity older than ${draft.security.activity_retention_days} days is deleted.`);
  if (draft.security.notification_retention_days < saved.security.notification_retention_days)
    effects.push(`Notifications older than ${draft.security.notification_retention_days} days are deleted.`);
  if (!draft.calendar.enabled && saved.calendar.enabled)
    effects.push('Members can no longer open their calendars, and calendar apps stop syncing. Events are kept.');
  if (!draft.webdav.enabled && saved.webdav.enabled) effects.push('Network drives connected to Folio stop working.');
  return effects;
}
