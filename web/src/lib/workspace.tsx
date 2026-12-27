import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { Session } from '@ory/client-fetch';
import { delMany } from 'idb-keyval';
import { toast } from 'sonner';
import type { Breadcrumb } from './api/models/breadcrumb';
import type { NodeDetails } from './api/models/node-details';
import type { EditorCapabilities } from './api/models/editor-capabilities';
import type { ResponseListing } from './api/models/response-listing';
import { getSession, logout, type SessionState } from './auth';
import { avatarImageSrc } from './avatar';
import {
  getCurrentUser,
  getCurrentUserSettings,
  updateCurrentUserSettings,
  userApiError,
} from './user';
import {
  addFavoriteFolder,
  addStarredNode,
  fileApiError,
  getEditorCapabilities,
  getFilesByIDs,
  getNodeDetails,
  getRoot,
  getRootNodes,
  listAncestors,
  listChildren,
  listFavoriteFolders,
  listRecentFiles,
  listSharedNodes,
  listStarredNodes,
  listTrash,
  purgeNodes,
  recordRecentFile,
  removeFavoriteFolder,
  removeStarredNode,
  restoreNodes,
  trashNodes,
} from './file-api';
import { applyUserSettings, preferencesToUserSettings } from './preferences';
import {
  accessFromNodeDetails,
  breadcrumbToFolder,
  byRecent,
  fileItemToItem,
  folderItemToItem,
  GB,
  MB,
  isDeleted,
  makeId,
  nestedItems,
  nodeDetailsToItem,
  normalizeIndexStatus,
  recentFileItemToItem,
  totalBytes,
  trashItemToItem,
  type AiIndexStatus,
  type CreateFileFormat,
  type Item,
  type ItemAccess,
} from './files';
import { defaultMember, defaultPreferences, type Person, type Preferences } from './sample';
import { getPublicInstance, type AdminPublicInstance } from './admin';
import { navigate, pages, useRoute, type Navigate, type Page } from './navigation';
import {
  clearNotifications as apiClearNotifications,
  listNotifications,
  markAllNotificationsRead as apiMarkAllNotificationsRead,
  markNotificationRead as apiMarkNotificationRead,
  type BackendNotification,
} from './notifications';
import { download, useStored } from './storage';

export type Modal =
  | { kind: 'preview'; id: string; timestamp?: number }
  | { kind: 'rename' | 'share' | 'description' | 'ingestion' | 'metadata'; id: string }
  | { kind: 'move' | 'delete'; ids: string[] }
  | { kind: 'create' | 'pin' | 'search' }
  | { kind: 'create-file'; format: CreateFileFormat; parentId?: string }
  | { kind: 'upload'; files?: File[] };

interface Activity {
  id: string;
  when: number;
  text: string;
  fileId?: string;
  notification?: boolean;
  read?: boolean;
}

type AuthStatus = 'loading' | 'anonymous' | 'aal2' | 'authenticated';

function identityTraits(session: Session): { email?: string; name?: string } {
  const traits = session.identity?.traits;
  if (!traits || typeof traits !== 'object') return {};
  const record = traits as { email?: unknown; name?: unknown };
  return {
    email: typeof record.email === 'string' && record.email ? record.email : undefined,
    name: typeof record.name === 'string' && record.name.trim() ? record.name.trim() : undefined,
  };
}

const LIST_PAGE_SIZE = 50;

const NOTIFICATION_PENDING_KEY = 'folio.v2.notifications.pending';
const NOTIFICATION_SHOWN_KEY = 'folio.v2.notifications.shown';
const NOTIFICATION_SYNC_KEY = 'folio.v2.notifications.last-sync';
const NOTIFICATION_SHOWN_TTL = 24 * 60 * 60 * 1000;

type PendingNotification = BackendNotification;

function readNotificationMap<T>(key: string): Record<string, T> {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Record<string, T>) : {};
  } catch {
    return {};
  }
}

function writeNotificationMap<T>(key: string, value: Record<string, T>) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    /* Cross-tab toast coordination is best effort. */
  }
}

function pendingToasts(): Record<string, PendingNotification> {
  return readNotificationMap<PendingNotification>(NOTIFICATION_PENDING_KEY);
}

function queuePendingToast(notification: PendingNotification) {
  const pending = pendingToasts();
  if (pending[notification.id]) return;
  pending[notification.id] = notification;
  writeNotificationMap(NOTIFICATION_PENDING_KEY, pending);
}

function removePendingToast(id: string) {
  const pending = pendingToasts();
  if (!pending[id]) return;
  delete pending[id];
  writeNotificationMap(NOTIFICATION_PENDING_KEY, pending);
}

function wasToastShown(id: string): boolean {
  const shown = readNotificationMap<number>(NOTIFICATION_SHOWN_KEY);
  return Boolean(shown[id]);
}

function markToastShown(id: string) {
  const now = Date.now();
  const shown = readNotificationMap<number>(NOTIFICATION_SHOWN_KEY);
  shown[id] = now;
  for (const [entryID, when] of Object.entries(shown)) {
    if (now - when > NOTIFICATION_SHOWN_TTL) delete shown[entryID];
  }
  writeNotificationMap(NOTIFICATION_SHOWN_KEY, shown);
}

function markNotificationSync() {
  try {
    localStorage.setItem(NOTIFICATION_SYNC_KEY, String(Date.now()));
  } catch {
    /* Storage can be disabled in a private browser. */
  }
}

function lastNotificationSync(): number {
  try {
    const value = Number(localStorage.getItem(NOTIFICATION_SYNC_KEY) ?? 0);
    return Number.isFinite(value) ? value : 0;
  } catch {
    return 0;
  }
}

function listingItems(listing: ResponseListing, parent: string, existing: Item[], access?: ItemAccess): Item[] {
  const previousById = new Map(existing.map((item) => [item.id, item]));
  return [
    ...(listing.folders ?? []).map((folder) =>
      folderItemToItem(folder, parent, folder.id ? previousById.get(folder.id) : undefined, access),
    ),
    ...(listing.files ?? []).map((file) =>
      fileItemToItem(file, parent, file.id ? previousById.get(file.id) : undefined, access),
    ),
  ];
}

function replaceDirectoryListing(
  listing: ResponseListing,
  parent: string,
  existing: Item[],
  replaceAll: boolean,
  access?: ItemAccess,
) {
  const mapped = listingItems(listing, parent, existing, access);
  const mappedIds = new Set(mapped.map((item) => item.id));
  if (replaceAll) {
    const trashed = existing.filter((item) => item.trash && !mappedIds.has(item.id));
    return [...mapped, ...trashed];
  }
  return [
    ...existing.filter((item) => !mappedIds.has(item.id) && (item.trash || item.parent !== parent)),
    ...mapped,
  ];
}

function appendDirectoryListing(listing: ResponseListing, parent: string, existing: Item[], access?: ItemAccess) {
  const mapped = listingItems(listing, parent, existing, access);
  const known = new Set(existing.map((item) => item.id));
  return [...existing, ...mapped.filter((item) => !known.has(item.id))];
}

function mergeLibraryItems(existing: Item[], updates: Item[]) {
  const byId = new Map(updates.map((item) => [item.id, item]));
  const known = new Set(existing.map((item) => item.id));
  const merged = existing.map((item) => ({ ...item, ...(byId.get(item.id) ?? {}) }));
  return [...merged, ...updates.filter((item) => !known.has(item.id))];
}

function addMissingItems(existing: Item[], additions: Item[]) {
  const known = new Set(existing.map((item) => item.id));
  return [...existing, ...additions.filter((item) => !known.has(item.id))];
}

function mergeAncestorFolders(existing: Item[], breadcrumbs: Breadcrumb[], access?: ItemAccess) {
  if (!breadcrumbs.length) return existing;
  const result = [...existing];
  let parent = '';
  for (const crumb of breadcrumbs) {
    if (!crumb.id) continue;
    if (crumb.kind === 'root') {
      parent = crumb.id;
      continue;
    }
    if (crumb.kind !== 'folder') {
      parent = crumb.id;
      continue;
    }
    const index = result.findIndex((item) => item.id === crumb.id);
    const previous = index >= 0 ? result[index] : undefined;
    const folder = breadcrumbToFolder(crumb, parent, previous, access);
    if (index >= 0) result[index] = folder;
    else result.push(folder);
    parent = crumb.id;
  }
  return result;
}

function useWorkspaceState() {
  const { route, page, section, query } = useRoute();
  const [authStatus, setAuthStatus] = useState<AuthStatus>('loading');
  const [session, setSession] = useState<Session | null>(null);
  const [pendingSettingsFlow, setPendingSettingsFlow] = useState<string | null>(null);
  const [items, setItems] = useStored<Item[]>('items', []);
  const itemsRef = useRef(items);
  itemsRef.current = items;
  const [members, setMembers] = useStored('members', () => [{ ...defaultMember }]);
  const [prefs, setPrefs] = useStored('preferences', defaultPreferences);
  const prefsRef = useRef(prefs);
  const settingsQueue = useRef<Promise<void>>(Promise.resolve());
  const [instance, setInstance] = useState<AdminPublicInstance>({});
  const [instanceLoaded, setInstanceLoaded] = useState(false);
  const [systemAdmin, setSystemAdmin] = useState(false);
  const [systemAdminReady, setSystemAdminReady] = useState(false);
  const [mfaRequired, setMfaRequired] = useState(false);
  const [activity, setActivity] = useStored<Activity[]>('activity', []);
  const [notifications, setNotifications] = useState<BackendNotification[]>([]);
  const [collapsed, setCollapsed] = useStored('collapsed', false);
  const [drawer, setDrawer] = useState(false);
  const [modal, setModal] = useState<Modal | null>(null);
  const [editor, setEditor] = useState<EditorCapabilities>({ enabled: false, extensions: [] });
  const [dark, setDark] = useState(false);
  const [rootId, setRootId] = useState<string | null>(null);
  const [rootLoading, setRootLoading] = useState(false);
  const [breadcrumbs, setBreadcrumbs] = useState<Breadcrumb[]>([]);
  const [directoryLoading, setDirectoryLoading] = useState(false);
  const [directoryError, setDirectoryError] = useState<string | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [directoryVersion, setDirectoryVersion] = useState(0);
  const [storage, setStorage] = useState<{ used?: number; quota?: number }>({});
  const [remoteRecent, setRemoteRecent] = useState<Item[] | null>(null);
  const recentItemsRef = useRef<Item[]>([]);
  const favoriteItemsRef = useRef<Item[]>([]);
  const starredItemsRef = useRef<Item[]>([]);
  const remoteInitialized = useRef(false);
  const directoryRequest = useRef(0);
  const currentUser = members.find((person) => person.id === 'me') ?? members[0] ?? defaultMember;
  const publicView =
    authStatus !== 'authenticated' ||
    page === 'login' ||
    page === 'register' ||
    page === 'registration' ||
    page === 'verification';
  const active = useMemo(() => items.filter((i) => !isDeleted(i, items)), [items]);
  const recent = useMemo(
    () => remoteRecent ?? active.filter((i) => !i.color && i.opened).sort(byRecent),
    [active, remoteRecent],
  );
  const currentFolder = page === 'folder' ? active.find((i) => i.id === section && i.color) : undefined;
  // Only folders opened so far are known locally, so that sum is just a stand-in until the server answers.
  const usage = storage.used ?? totalBytes(items.filter((i) => i.owner === 'me'));
  const admin = useMemo(() => {
    const quotaBytes = instance.default_quota_bytes ?? 100_000_000_000;
    const uploadBytes = instance.max_upload_bytes ?? 500_000_000;
    return {
      workspace: instance.workspace_name?.trim() || 'My workspace',
      contact: '',
      region: '',
      quota: String(quotaBytes / GB),
      uploadSize: String(uploadBytes / MB),
      trashDays: String(instance.trash_retention_days ?? 30),
      versioning: instance.versioning ?? true,
      sharing: false,
      ai: instance.ai_enabled ?? true,
      calendar: instance.calendar_enabled ?? true,
      aiDescriptions: instance.ai_descriptions_enabled ?? true,
      autoIndex: instance.index_new_uploads_by_default ?? true,
      reingestOnUpdate: instance.ai_reingest_on_update ?? false,
      recognition: true,
      model: '',
      embedding: '',
      chunk: '',
      provider: 'Qdrant',
      retention: '90',
      requireMfa: instance.require_mfa ?? false,
      inviteOnly: instance.invite_only ?? false,
      session: '720',
    };
  }, [instance]);
  const capacity = storage.quota ?? Number(admin.quota) * GB;
  const statusPercent = Math.min(100, Math.round((usage / capacity) * 100));

  const refreshInstance = useCallback(async () => {
    try {
      const next = await getPublicInstance();
      setInstance(next);
      return next;
    } catch {
      return null;
    } finally {
      setInstanceLoaded(true);
    }
  }, []);

  useEffect(() => {
    void refreshInstance();
  }, [refreshInstance]);

  const go: Navigate = useCallback((...args) => {
    setModal(null);
    setDrawer(false);
    document.getElementById('workspace')?.scrollTo(0, 0);
    navigate(...args);
  }, []);

  const applySession = useCallback((next: Session | null) => {
    setSession(next);
    setAuthStatus(next ? 'authenticated' : 'anonymous');
  }, []);

  const syncIdentity = useCallback(
    (next: Session) => {
      const { email, name } = identityTraits(next);
      if (!email && !name) return;
      setMembers((list) =>
        list.map((person, index) => {
          const isCurrent = person.id === 'me' || (index === 0 && !list.some((item) => item.id === 'me'));
          if (!isCurrent) return person;
          if ((!email || person.email === email) && (!name || person.name === name)) return person;
          return {
            ...person,
            ...(email ? { email } : {}),
            ...(name ? { name } : {}),
          };
        }),
      );
    },
    [setMembers],
  );

  const rememberOwners = useCallback(
    (detailsList: NodeDetails[]) => {
      const owners = new Map<string, Person>();
      for (const details of detailsList) {
        if (!details.owner_id || details.role === 'owner') continue;
        if (owners.has(details.owner_id)) continue;
        owners.set(details.owner_id, {
          id: details.owner_id,
          name: details.owner_name?.trim() || details.owner_email || 'Member',
          email: details.owner_email || '',
          role: 'Member',
        });
      }
      if (!owners.size) return;
      setMembers((list) => {
        let changed = false;
        const next = [...list];
        for (const owner of owners.values()) {
          const index = next.findIndex((person) => person.id === owner.id);
          if (index >= 0) {
            if (next[index].name !== owner.name || next[index].email !== owner.email) {
              next[index] = { ...next[index], name: owner.name, email: owner.email };
              changed = true;
            }
          } else {
            next.push(owner);
            changed = true;
          }
        }
        return changed ? next : list;
      });
    },
    [setMembers],
  );

  const syncCurrentUser = useCallback(async () => {
    const [userResult, settingsResult, recentResult, favoritesResult, starredResult, trashResult, sharedResult, editorResult] =
      await Promise.allSettled([
        getCurrentUser(),
        getCurrentUserSettings(),
        listRecentFiles(),
        listFavoriteFolders(),
        listStarredNodes(),
        listTrash(200),
        listSharedNodes(),
        getEditorCapabilities(),
      ]);

    if (userResult.status === 'fulfilled') {
      const user = userResult.value;
      const isAdmin = Boolean(user.system_admin);
      setSystemAdmin(isAdmin);
      setStorage({ used: user.used_bytes, quota: user.quota_bytes });
      setMfaRequired(Boolean(user.mfa_required));
      const role = isAdmin ? 'System admin' : 'Member';
      setMembers((list) =>
        list.map((person, index) => {
          const isCurrent = person.id === 'me' || (index === 0 && !list.some((item) => item.id === 'me'));
          if (!isCurrent) return person;
          const name = user.name?.trim();
          const avatar = avatarImageSrc(user.avatar);
          if ((!name || person.name === name) && person.avatar === avatar && person.role === role)
            return person;
          return {
            ...person,
            ...(name ? { name } : {}),
            avatar,
            role,
          };
        }),
      );
    }
    setSystemAdminReady(true);

    if (settingsResult.status === 'fulfilled') {
      const loaded = settingsResult.value.settings;
      if (loaded) {
        setPrefs((prev) => {
          const next = applyUserSettings(prev, loaded);
          prefsRef.current = next;
          return next;
        });
      }
    }

    if (recentResult.status === 'fulfilled') {
      const previousById = new Map(itemsRef.current.map((item) => [item.id, item]));
      const mapped = recentResult.value
        .filter((file) => Boolean(file.id))
        .map((file) => {
          const previous = previousById.get(file.id!);
          return recentFileItemToItem(file, previous?.parent ?? '', previous);
        });
      recentItemsRef.current = mapped;
      setRemoteRecent(mapped);
      setItems((prev) => mergeLibraryItems(prev, mapped));
    }

    if (favoritesResult.status === 'fulfilled') {
      const favoriteIds = new Set(
        favoritesResult.value.map((folder) => folder.id).filter((id): id is string => Boolean(id)),
      );
      const previousById = new Map(itemsRef.current.map((item) => [item.id, item]));
      const mapped = favoritesResult.value
        .filter((folder) => Boolean(folder.id))
        .map((folder) => {
          const previous = previousById.get(folder.id!);
          return { ...folderItemToItem(folder, previous?.parent ?? '', previous), pinned: true };
        });
      favoriteItemsRef.current = mapped;
      setItems((prev) => {
        const unpinned = prev.map((item) =>
          item.color && item.remote && item.pinned && !favoriteIds.has(item.id)
            ? { ...item, pinned: false }
            : item,
        );
        return mergeLibraryItems(unpinned, mapped);
      });
    }

    if (starredResult.status === 'fulfilled') {
      const { folders = [], files = [] } = starredResult.value;
      const previousById = new Map(itemsRef.current.map((item) => [item.id, item]));
      const mapped = [
        ...folders
          .filter((folder) => Boolean(folder.id))
          .map((folder) => {
            const previous = previousById.get(folder.id!);
            return { ...folderItemToItem(folder, previous?.parent ?? '', previous), starred: true };
          }),
        ...files
          .filter((file) => Boolean(file.id))
          .map((file) => {
            const previous = previousById.get(file.id!);
            return { ...fileItemToItem(file, previous?.parent ?? '', previous), starred: true };
          }),
      ];
      const starredIds = new Set(mapped.map((item) => item.id));
      starredItemsRef.current = mapped;
      setItems((prev) => {
        const unstarred = prev.map((item) =>
          item.remote && item.starred && !starredIds.has(item.id)
            ? { ...item, starred: false }
            : item,
        );
        return mergeLibraryItems(unstarred, mapped);
      });
    }

    if (trashResult.status === 'fulfilled') {
      const mapped = (trashResult.value.items ?? [])
        .filter((item) => Boolean(item.id))
        .map((item) => trashItemToItem(item));
      const trashById = new Map(mapped.map((item) => [item.id, item]));
      setItems((prev) => {
        const next: Item[] = [];
        const known = new Set<string>();
        for (const item of prev) {
          const trashed = trashById.get(item.id);
          if (trashed) {
            next.push({
              ...item,
              ...trashed,
              parent: item.parent || trashed.parent,
              starred: false,
              pinned: false,
              opened: undefined,
            });
            known.add(item.id);
            continue;
          }
          if (item.trash) continue;
          next.push(item);
          known.add(item.id);
        }
        for (const item of mapped) {
          if (known.has(item.id)) continue;
          next.push({ ...item, starred: false, pinned: false, opened: undefined });
        }
        return next;
      });
    }

    if (editorResult.status === 'fulfilled') {
      setEditor(editorResult.value);
    }

    if (sharedResult.status === 'fulfilled') {
      const shared = sharedResult.value;
      rememberOwners(shared);
      const previousById = new Map(itemsRef.current.map((item) => [item.id, item]));
      const mapped = shared
        .filter((details) => Boolean(details.id))
        .map((details) => {
          const previous = previousById.get(details.id!);
          return {
            ...nodeDetailsToItem(details, details.parent_id ?? previous?.parent ?? '', previous),
            sharedRoot: true,
          };
        });
      const sharedIds = new Set(mapped.map((item) => item.id));
      setItems((prev) => {
        const unshared = prev.map((item) =>
          item.sharedRoot && !sharedIds.has(item.id) ? { ...item, sharedRoot: false } : item,
        );
        return mergeLibraryItems(unshared, mapped);
      });
    }
  }, [rememberOwners, setItems, setMembers, setPrefs]);

  const refreshUsage = useCallback(async () => {
    const user = await getCurrentUser().catch(() => null);
    if (user) setStorage({ used: user.used_bytes, quota: user.quota_bytes });
  }, []);

  useEffect(() => {
    if (directoryVersion > 0) void refreshUsage();
  }, [directoryVersion, refreshUsage]);

  const refreshSession = useCallback(async (): Promise<SessionState> => {
    try {
      const state = await getSession();
      if (state.status === 'authenticated') {
        applySession(state.session);
        syncIdentity(state.session);
        await syncCurrentUser();
      } else {
        applySession(null);
        setAuthStatus(state.status);
      }
      return state;
    } catch {
      applySession(null);
      return { status: 'anonymous' };
    }
  }, [applySession, syncIdentity, syncCurrentUser]);

  const establishSession = useCallback(
    (
      next: Session,
      destination?: {
        page?: Page;
        section?: string;
        params?: Record<string, string>;
        settingsFlowId?: string;
      },
    ) => {
      applySession(next);
      syncIdentity(next);
      void syncCurrentUser();
      if (destination?.settingsFlowId) setPendingSettingsFlow(destination.settingsFlowId);
      go(destination?.page ?? 'files', destination?.section ?? '', destination?.params);
    },
    [applySession, syncIdentity, syncCurrentUser, go],
  );

  const addLog = useCallback(
    (text: string, fileId?: string, notification = false) => {
      setActivity((list) =>
        [{ id: makeId(), when: Date.now(), text, fileId, notification }, ...list].slice(0, 100),
      );
    },
    [setActivity],
  );

  const updatePreferences = useCallback(
    (patch: Partial<Preferences>) => {
      const next = { ...prefsRef.current, ...patch };
      prefsRef.current = next;
      setPrefs(next);
      const payload = preferencesToUserSettings(next);
      settingsQueue.current = settingsQueue.current
        .catch(() => undefined)
        .then(async () => {
          await updateCurrentUserSettings(payload);
        })
        .catch((error: unknown) => {
          toast.error(userApiError(error, 'Could not save your settings. Please try again.'));
        });
    },
    [setPrefs],
  );

  function update(ids: string[], patch: Partial<Item>) {
    setItems((list) => list.map((i) => (ids.includes(i.id) ? { ...i, ...patch } : i)));
  }

  function openNotification(notification: BackendNotification) {
    if (!notification.read_at) {
      const now = new Date().toISOString();
      setNotifications((list) =>
        list.map((item) => (item.id === notification.id ? { ...item, read_at: item.read_at ?? now } : item)),
      );
      void apiMarkNotificationRead(notification.id).catch(() => undefined);
    }
    const target = notification.data?.target;
    if (target?.kind === 'storage') {
      go('settings', 'storage');
      return;
    }
    if (!target?.id) {
      if (notification.type.startsWith('calendar_')) go('calendar');
      return;
    }
    if (target.kind === 'calendar_event' || target.kind === 'calendar') {
      if (target.kind === 'calendar_event') go('calendar', '', { event: target.id });
      else go('calendar');
      return;
    }
    const existing = active.find((item) => item.id === target.id);
    if (existing) {
      openItem(existing);
      return;
    }
    if (target.kind === 'folder') {
      go('folder', target.id);
      return;
    }
    void getNodeDetails(target.id)
      .then((details) => openItem(nodeDetailsToItem(details, details.parent_id ?? '')))
      .catch(() => go('files'));
  }

  function openItem(item: Item, options?: { timestamp?: number }) {
    if (item.color && !item.trash) {
      go('folder', item.id);
      return;
    }
    if (!item.trash) {
      const stamp = Date.now();
      update([item.id], { opened: stamp });
      if (item.remote) {
        const entry = { ...item, opened: stamp };
        setRemoteRecent((prev) => {
          const next = [entry, ...(prev ?? []).filter((i) => i.id !== item.id)].slice(0, 50);
          recentItemsRef.current = next;
          return next;
        });
        void recordRecentFile(item.id).catch(() => undefined);
      }
    }
    setModal({
      kind: 'preview',
      id: item.id,
      ...(options?.timestamp === undefined ? {} : { timestamp: options.timestamp }),
    });
  }

  function toggle(item: Item, field: 'starred' | 'pinned', silent = false) {
    const nextValue = !item[field];
    const msg =
      field === 'starred'
        ? nextValue
          ? 'Added to Starred'
          : 'Removed from Starred'
        : nextValue
          ? 'Folder pinned'
          : 'Folder unpinned';
    if (item.remote && (field === 'starred' || field === 'pinned')) {
      update([item.id], { [field]: nextValue });
      if (field === 'starred') {
        if (nextValue) {
          starredItemsRef.current = [
            ...starredItemsRef.current.filter((node) => node.id !== item.id),
            { ...item, starred: true },
          ];
        } else {
          starredItemsRef.current = starredItemsRef.current.filter((node) => node.id !== item.id);
        }
        const request = nextValue ? addStarredNode(item.id) : removeStarredNode(item.id);
        void request.catch((error: unknown) => {
          update([item.id], { starred: !nextValue });
          if (nextValue) {
            starredItemsRef.current = starredItemsRef.current.filter((node) => node.id !== item.id);
          } else {
            starredItemsRef.current = [...starredItemsRef.current, item];
          }
          toast.error(fileApiError(error, 'Could not update starred items. Please try again.'));
        });
      } else {
        if (nextValue) {
          favoriteItemsRef.current = [
            ...favoriteItemsRef.current.filter((folder) => folder.id !== item.id),
            { ...item, pinned: true },
          ];
        } else {
          favoriteItemsRef.current = favoriteItemsRef.current.filter((folder) => folder.id !== item.id);
        }
        const request = nextValue ? addFavoriteFolder(item.id) : removeFavoriteFolder(item.id);
        void request.catch((error: unknown) => {
          update([item.id], { pinned: !nextValue });
          if (nextValue) {
            favoriteItemsRef.current = favoriteItemsRef.current.filter((folder) => folder.id !== item.id);
          } else {
            favoriteItemsRef.current = [...favoriteItemsRef.current, item];
          }
          toast.error(fileApiError(error, 'Could not update favorite folders. Please try again.'));
        });
      }
      if (!silent) toast.success(msg);
      return;
    }
    update([item.id], { [field]: nextValue });
    if (!silent) toast.success(msg);
  }

  async function restore(ids: string[]) {
    const targets = itemsRef.current.filter((item) => ids.includes(item.id));
    const remoteIds = targets.filter((item) => item.remote).map((item) => item.id);
    if (remoteIds.length) {
      try {
        await restoreNodes(remoteIds);
      } catch (error) {
        toast.error(fileApiError(error, 'Could not restore those items. Please try again.'));
        return;
      }
    }
    setItems((list) =>
      list.map((item) =>
        ids.includes(item.id)
          ? { ...item, trash: undefined, indexStatus: item.remote && !item.color ? 'pending' : item.indexStatus }
          : item,
      ),
    );
    setModal(null);
    const message = ids.length > 1 ? `${ids.length} items restored` : 'Item restored';
    addLog(message, ids[0]);
    toast.success(message);
    refreshDirectory();
  }

  async function trash(ids: string[]) {
    const targets = itemsRef.current.filter((item) => ids.includes(item.id));
    const remoteIds = targets.filter((item) => item.remote).map((item) => item.id);
    if (remoteIds.length) {
      try {
        await trashNodes(remoteIds);
      } catch (error) {
        toast.error(fileApiError(error, 'Could not move those items to Trash. Please try again.'));
        return;
      }
    }
    const stamp = Date.now();
    const affected = nestedItems(ids, itemsRef.current);
    const affectedIds = new Set(affected.map((item) => item.id));
    setItems((list) =>
      list.map((item) => {
        if (!affectedIds.has(item.id)) return item;
        return {
          ...item,
          ...(ids.includes(item.id) ? { trash: stamp } : {}),
          opened: undefined,
          starred: false,
          pinned: false,
        };
      }),
    );
    recentItemsRef.current = recentItemsRef.current.filter((item) => !affectedIds.has(item.id));
    favoriteItemsRef.current = favoriteItemsRef.current.filter((item) => !affectedIds.has(item.id));
    starredItemsRef.current = starredItemsRef.current.filter((item) => !affectedIds.has(item.id));
    setRemoteRecent((prev) => (prev ? prev.filter((item) => !affectedIds.has(item.id)) : prev));
    setModal(null);
    if (currentFolder && ids.includes(currentFolder.id)) {
      if (currentFolder.parent && currentFolder.parent !== rootId) go('folder', currentFolder.parent);
      else go('files');
    }
    const label = ids.length > 1 ? `${ids.length} items` : targets[0]?.name;
    const message = `Moved ${label} to Trash`;
    addLog(message);
    toast.success(message, { action: { label: 'Undo', onClick: () => void restore(ids) } });
  }

  async function purge(ids: string[]) {
    const targets = itemsRef.current.filter((item) => ids.includes(item.id));
    const remoteIds = targets.filter((item) => item.remote).map((item) => item.id);
    try {
      if (remoteIds.length) {
        await purgeNodes(remoteIds);
        void refreshUsage();
      }
      const removed = nestedItems(ids, itemsRef.current);
      const blobs = removed.filter((item) => item.uploaded).map((item) => item.id);
      if (blobs.length) await delMany(blobs).catch(() => undefined);
      const deletedIds = new Set(removed.map((item) => item.id));
      setItems((list) => list.filter((item) => !deletedIds.has(item.id)));
      recentItemsRef.current = recentItemsRef.current.filter((item) => !deletedIds.has(item.id));
      favoriteItemsRef.current = favoriteItemsRef.current.filter((item) => !deletedIds.has(item.id));
      starredItemsRef.current = starredItemsRef.current.filter((item) => !deletedIds.has(item.id));
      setRemoteRecent((prev) => (prev ? prev.filter((item) => !deletedIds.has(item.id)) : prev));
      setModal(null);
      const message = `Permanently deleted ${ids.length === 1 ? '1 item' : ids.length + ' items'}`;
      addLog(message);
      toast.success(message);
    } catch (error) {
      toast.error(fileApiError(error, 'Could not remove those files. Try again.'));
    }
  }

  function downloadItems(chosen: Item[]) {
    return download(chosen, active);
  }

  function refreshDirectory() {
    setDirectoryVersion((value) => value + 1);
  }

  async function loadMore() {
    if (!nextCursor || loadingMore || !rootId || authStatus !== 'authenticated') return;
    if (page !== 'files' && page !== 'folders' && page !== 'folder') return;
    if (page === 'folder' && !section) return;
    const parent = page === 'folder' ? section : rootId;
    const request = directoryRequest.current;
    const cursor = nextCursor;
    setLoadingMore(true);
    try {
      const listing =
        page === 'folder'
          ? await listChildren(section, LIST_PAGE_SIZE, cursor)
          : await getRootNodes(LIST_PAGE_SIZE, cursor);
      if (request !== directoryRequest.current) return;
      const folder = page === 'folder' ? itemsRef.current.find((item) => item.id === section) : undefined;
      const access = folder ? { owner: folder.owner, shareRole: folder.shareRole } : undefined;
      setItems((prev) => appendDirectoryListing(listing, parent, prev, access));
      setNextCursor(listing.next_cursor || null);
    } catch (error) {
      if (request === directoryRequest.current) {
        toast.error(fileApiError(error, 'Could not load more files.'));
      }
    } finally {
      if (request === directoryRequest.current) setLoadingMore(false);
    }
  }

  async function signOut(): Promise<boolean> {
    toast.dismiss();
    try {
      await logout();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not sign out. Please try again.');
      return false;
    }
    applySession(null);
    go('login');
    return true;
  }

  useEffect(() => {
    void refreshSession();
  }, [refreshSession]);

  useEffect(() => {
    if (authStatus !== 'authenticated') {
      remoteInitialized.current = false;
      setSystemAdmin(false);
      setSystemAdminReady(false);
      setMfaRequired(false);
      directoryRequest.current += 1;
      recentItemsRef.current = [];
      favoriteItemsRef.current = [];
      starredItemsRef.current = [];
      setRemoteRecent(null);
      setRootId(null);
      setRootLoading(false);
      setBreadcrumbs([]);
      setDirectoryLoading(false);
      setDirectoryError(null);
      setNextCursor(null);
      setLoadingMore(false);
      return;
    }
    let cancelled = false;
    remoteInitialized.current = false;
    setRootLoading(true);
    getRoot()
      .then((root) => {
        if (cancelled) return;
        if (!root.id) throw new Error('Root node id is missing.');
        setRootId(root.id);
      })
      .catch(() => {
        if (!cancelled) setRootId(null);
      })
      .finally(() => {
        if (!cancelled) setRootLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [authStatus]);

  useEffect(() => {
    if (authStatus !== 'authenticated' || !rootId) return;
    const directoryPage = page === 'files' || page === 'folders' || (page === 'folder' && Boolean(section));
    if (!directoryPage) {
      directoryRequest.current += 1;
      setBreadcrumbs([]);
      setDirectoryError(null);
      setDirectoryLoading(false);
      setLoadingMore(false);
      setNextCursor(null);
      return;
    }
    let cancelled = false;
    const request = ++directoryRequest.current;
    const parent = page === 'folder' ? section : rootId;
    setDirectoryLoading(true);
    setDirectoryError(null);
    setLoadingMore(false);
    setNextCursor(null);
    setBreadcrumbs([]);
    void (async () => {
      const listingPromise =
        page === 'folder' ? listChildren(section, LIST_PAGE_SIZE) : getRootNodes(LIST_PAGE_SIZE);
      const ancestorsPromise =
        page === 'folder' ? listAncestors(section) : Promise.resolve<Breadcrumb[]>([]);
      const detailsPromise =
        page === 'folder' ? getNodeDetails(section) : Promise.resolve<NodeDetails | null>(null);
      const [listingResult, ancestorsResult, detailsResult] = await Promise.allSettled([
        listingPromise,
        ancestorsPromise,
        detailsPromise,
      ]);
      if (cancelled || request !== directoryRequest.current) return;
      const trail = ancestorsResult.status === 'fulfilled' ? ancestorsResult.value : [];
      const details = detailsResult.status === 'fulfilled' ? detailsResult.value : null;
      if (details) rememberOwners([details]);
      if (page === 'folder' && ancestorsResult.status === 'fulfilled') setBreadcrumbs(trail);
      const existingFolder = page === 'folder' ? itemsRef.current.find((item) => item.id === section) : undefined;
      const access: ItemAccess | undefined = details
        ? accessFromNodeDetails(details)
        : existingFolder
          ? { owner: existingFolder.owner, shareRole: existingFolder.shareRole }
          : undefined;
      const folderParent = details
        ? trail.length >= 2
          ? trail[trail.length - 2].id ?? ''
          : details.role === 'owner'
            ? details.parent_id ?? ''
            : ''
        : '';
      if (listingResult.status === 'fulfilled') {
        const listing = listingResult.value;
        setItems((prev) => {
          const replaceAll = !remoteInitialized.current;
          const previousById = new Map(prev.map((item) => [item.id, item]));
          let next = prev;
          if (details) {
            const folder = {
              ...nodeDetailsToItem(details, folderParent, previousById.get(section)),
              sharedRoot: previousById.get(section)?.sharedRoot,
            };
            next = mergeLibraryItems(next, [folder]);
          }
          next = replaceDirectoryListing(listing, parent, next, replaceAll, access);
          if (page === 'folder' && trail.length) next = mergeAncestorFolders(next, trail, access);
          next = addMissingItems(next, [
            ...favoriteItemsRef.current,
            ...(recentItemsRef.current ?? []),
            ...starredItemsRef.current,
          ]);
          return next;
        });
        remoteInitialized.current = true;
        setNextCursor(listing.next_cursor || null);
        setDirectoryError(null);
      } else {
        if (page === 'folder' && trail.length) {
          setItems((prev) => mergeAncestorFolders(prev, trail, access));
        }
        setDirectoryError(
          fileApiError(
            listingResult.reason,
            page === 'folder' ? 'Could not load this folder.' : 'Could not load your files.',
          ),
        );
      }
      setDirectoryLoading(false);
    })();
    return () => {
      cancelled = true;
    };
  }, [authStatus, rootId, page, section, directoryVersion, rememberOwners, setItems]);

  useEffect(() => {
    prefsRef.current = prefs;
  }, [prefs]);

  useEffect(() => {
    if (!mfaRequired) return;
    if (page !== 'settings' || section !== 'security') {
      go('settings', 'security');
    }
  }, [mfaRequired, page, section, go]);

  useEffect(() => {
    if (session) syncIdentity(session);
  }, [session, syncIdentity]);

  useEffect(() => {
    document.title = `${page === 'register' || page === 'registration' ? 'Create account' : publicView ? 'Sign in' : currentFolder?.name || pages[page]} | Folio`;
  }, [page, currentFolder?.name, publicView]);

  useEffect(() => {
    const media = window.matchMedia('(prefers-color-scheme: dark)');
    function updateTheme() {
      const isDark = prefs.theme === 'Dark' || (prefs.theme === 'System' && media.matches);
      document.documentElement.classList.toggle('dark', isDark);
      setDark(isDark);
    }
    updateTheme();
    media.addEventListener('change', updateTheme);
    return () => media.removeEventListener('change', updateTheme);
  }, [prefs.theme]);

  useEffect(() => {
    setDrawer(false);
    const previewId = new URLSearchParams(route.split('?')[1]).get('preview');
    document.getElementById('workspace')?.scrollTo(0, 0);
    if (!previewId) {
      setModal(null);
      return;
    }
    if (authStatus !== 'authenticated') return;
    let cancelled = false;
    setModal({ kind: 'preview', id: previewId });
    getNodeDetails(previewId)
      .then((details) => {
        if (cancelled) return;
        rememberOwners([details]);
        const previous = itemsRef.current.find((item) => item.id === previewId);
        const mapped = nodeDetailsToItem(details, details.parent_id ?? previous?.parent ?? '', previous);
        setItems((prev) => mergeLibraryItems(prev, [mapped]));
      })
      .catch(() => {
        if (cancelled) return;
        setItems((prev) => prev.filter((item) => item.id !== previewId));
      });
    return () => {
      cancelled = true;
    };
  }, [authStatus, rememberOwners, route, setItems]);

  useEffect(() => {
    if (publicView) return;
    function handleKeys(event: KeyboardEvent) {
      if (event.key.toLowerCase() === 'k' && (event.metaKey || event.ctrlKey)) {
        event.preventDefault();
        setModal((prev) => (prev?.kind === 'search' ? null : { kind: 'search' }));
      }
    }
    window.addEventListener('keydown', handleKeys);
    return () => window.removeEventListener('keydown', handleKeys);
  }, [publicView]);

  const pendingIndexKey = items
    .filter((item) => item.remote && !item.trash && (item.indexStatus === 'pending' || item.indexStatus === 'processing'))
    .map((item) => `${item.id}:${item.indexStatus}`)
    .sort()
    .join(',');

  useEffect(() => {
    if (!pendingIndexKey || authStatus !== 'authenticated') return;
    const ids = pendingIndexKey.split(',').map((entry) => entry.split(':')[0]);
    let cancelled = false;
    const poll = () => {
      getFilesByIDs(ids)
        .then((files) => {
          if (cancelled) return;
          const statuses = new Map<string, { status?: AiIndexStatus; indexedAt?: number }>();
          for (const file of files) {
            if (!file.id) continue;
            const status = normalizeIndexStatus(file.index_status);
            const parsed = file.indexed_at ? Date.parse(file.indexed_at) : NaN;
            statuses.set(file.id, {
              status,
              indexedAt: Number.isFinite(parsed) ? parsed : undefined,
            });
          }
          if (!statuses.size) return;
          setItems((list) =>
            list.map((item) => {
              const info = statuses.get(item.id);
              if (!info) return item;
              const nextStatus = info.status ?? item.indexStatus;
              const nextIndexedAt = info.status === 'indexed' || info.status === 'skipped' ? info.indexedAt : item.indexedAt;
              if (nextStatus === item.indexStatus && nextIndexedAt === item.indexedAt) return item;
              return { ...item, indexStatus: nextStatus, indexedAt: nextIndexedAt };
            }),
          );
        })
        .catch(() => undefined);
    };
    const initial = window.setTimeout(poll, 400);
    const interval = window.setInterval(poll, 2500);
    return () => {
      cancelled = true;
      window.clearTimeout(initial);
      window.clearInterval(interval);
    };
  }, [authStatus, pendingIndexKey, setItems]);

  const markAllNotificationsRead = useCallback(async () => {
    const now = new Date().toISOString();
    setNotifications((list) => list.map((item) => (item.read_at ? item : { ...item, read_at: now })));
    try {
      await apiMarkAllNotificationsRead();
    } catch {
      /* The next sync will restore the server state. */
    }
  }, []);

  const clearNotifications = useCallback(async () => {
    setNotifications([]);
    try {
      await apiClearNotifications();
    } catch {
      /* The next sync will restore the server state. */
    }
  }, []);

  const openNotificationRef = useRef(openNotification);
  openNotificationRef.current = openNotification;

  useEffect(() => {
    if (authStatus !== 'authenticated' || publicView) {
      setNotifications([]);
      return;
    }
    let cancelled = false;
    let source: EventSource | null = null;

    const upsert = (incoming: BackendNotification) => {
      setNotifications((list) => {
        const index = list.findIndex((item) => item.id === incoming.id);
        if (index >= 0) {
          const next = [...list];
          next[index] = incoming;
          return next;
        }
        return [incoming, ...list].slice(0, 100);
      });
    };

    const showToast = (notification: BackendNotification) => {
      if (wasToastShown(notification.id)) {
        removePendingToast(notification.id);
        return;
      }
      markToastShown(notification.id);
      removePendingToast(notification.id);
      toast(notification.title, {
        id: `notification-${notification.id}`,
        description: notification.body || undefined,
        duration: 9000,
        action: { label: 'Open', onClick: () => openNotificationRef.current(notification) },
      });
    };

    const flushPendingToasts = () => {
      if (document.visibilityState !== 'visible' || !document.hasFocus()) return;
      for (const notification of Object.values(pendingToasts())) {
        if (wasToastShown(notification.id)) {
          removePendingToast(notification.id);
          continue;
        }
        showToast(notification);
      }
    };

    const syncList = async () => {
      try {
        const response = await listNotifications();
        if (cancelled) return;
        const previousSync = lastNotificationSync();
        if (previousSync > 0) {
          for (const item of response.items) {
            if (item.read_at) continue;
            const created = Date.parse(item.created_at);
            if (Number.isFinite(created) && created > previousSync) queuePendingToast(item);
          }
        }
        markNotificationSync();
        setNotifications(response.items);
        flushPendingToasts();
      } catch {
        /* Offline or signed out; SSE will sync when it reconnects. */
      }
    };

    const onNotification = (event: MessageEvent) => {
      try {
        const notification = JSON.parse(event.data) as BackendNotification;
        upsert(notification);
        markNotificationSync();
        if (document.visibilityState === 'visible' && document.hasFocus()) showToast(notification);
        else queuePendingToast(notification);
      } catch {
        /* Ignore malformed events. */
      }
    };

    const onRead = (event: MessageEvent) => {
      try {
        const payload = JSON.parse(event.data) as { id?: string; read_at?: string };
        if (!payload.id) return;
        setNotifications((list) =>
          list.map((item) =>
            item.id === payload.id ? { ...item, read_at: item.read_at ?? payload.read_at ?? new Date().toISOString() } : item,
          ),
        );
      } catch {
        /* Ignore malformed events. */
      }
    };

    const onReadAll = () => {
      const now = new Date().toISOString();
      setNotifications((list) => list.map((item) => (item.read_at ? item : { ...item, read_at: now })));
    };

    const onDeleted = (event: MessageEvent) => {
      try {
        const payload = JSON.parse(event.data) as { id?: string };
        if (!payload.id) return;
        setNotifications((list) => list.filter((item) => item.id !== payload.id));
      } catch {
        /* Ignore malformed events. */
      }
    };

    const onCleared = () => setNotifications([]);

    void syncList();
    source = new EventSource('/api/v1/notifications/stream');
    source.addEventListener('ready', () => void syncList());
    source.addEventListener('notification', onNotification);
    source.addEventListener('notification_read', onRead);
    source.addEventListener('notifications_read', onReadAll);
    source.addEventListener('notification_deleted', onDeleted);
    source.addEventListener('notifications_cleared', onCleared);
    window.addEventListener('focus', flushPendingToasts);
    document.addEventListener('visibilitychange', flushPendingToasts);

    return () => {
      cancelled = true;
      source?.close();
      window.removeEventListener('focus', flushPendingToasts);
      document.removeEventListener('visibilitychange', flushPendingToasts);
    };
  }, [authStatus, publicView]);

  return {
    page,
    section,
    query,
    route,
    go,
    rootId,
    rootLoading,
    breadcrumbs,
    directoryLoading,
    directoryError,
    hasMore: Boolean(nextCursor),
    loadingMore,
    loadMore,
    refreshDirectory,
    currentFolder,
    publicView,
    authStatus,
    session,
    pendingSettingsFlow,
    setPendingSettingsFlow,
    establishSession,
    refreshSession,
    signOut,
    dark,
    currentUser,
    members,
    setMembers,
    prefs,
    setPrefs,
    updatePreferences,
    admin,
    editor,
    instance,
    instanceLoaded,
    refreshInstance,
    mfaRequired,
    systemAdmin,
    systemAdminReady,
    activity,
    setActivity,
    addLog,
    notifications,
    openNotification,
    markAllNotificationsRead,
    clearNotifications,
    usage,
    capacity,
    statusPercent,
    collapsed,
    setCollapsed,
    drawer,
    setDrawer,
    modal,
    setModal,
    items,
    setItems,
    update,
    active,
    recent,
    openItem,
    toggle,
    trash,
    restore,
    purge,
    downloadItems,
  };
}

const WorkspaceContext = createContext<ReturnType<typeof useWorkspaceState> | null>(null);

export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const state = useWorkspaceState();
  return <WorkspaceContext.Provider value={state}>{children}</WorkspaceContext.Provider>;
}

export function useWorkspace() {
  const context = useContext(WorkspaceContext);
  if (!context) throw new Error('Missing workspace provider');
  return context;
}
