import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { Session } from '@ory/client-fetch';
import { delMany } from 'idb-keyval';
import { toast } from 'sonner';
import { getSession, logout, type SessionState } from './auth';
import { avatarImageSrc } from './avatar';
import {
  getCurrentUser,
  getCurrentUserSettings,
  updateCurrentUserSettings,
  userApiError,
} from './user';
import { applyUserSettings, preferencesToUserSettings } from './preferences';
import {
  ancestors,
  byRecent,
  GB,
  isDeleted,
  makeId,
  nestedItems,
  totalBytes,
  uniqueName,
  type Item,
} from './files';
import { defaultAdmin, defaultPreferences, minutesAgo, people, sampleItems, type Preferences } from './sample';
import { navigate, pages, useRoute, type Navigate, type Page } from './navigation';
import { download, useStored } from './storage';

export type Modal =
  | { kind: 'preview' | 'rename' | 'share'; id: string }
  | { kind: 'move' | 'delete'; ids: string[] }
  | { kind: 'create' | 'pin' | 'search' }
  | { kind: 'upload'; files?: File[] };

interface Activity {
  id: string;
  when: number;
  text: string;
  fileId?: string;
  notification?: boolean;
  read?: boolean;
}

const initialActivity = (): Activity[] => [
  {
    id: 'first',
    text: 'Mia Chen shared Q3 Budget.xlsx with you',
    fileId: 'budget',
    when: minutesAgo(125),
    notification: true,
  },
  {
    id: 'second',
    text: 'Brand Guidelines.pdf is ready for AI Search',
    fileId: 'guidelines',
    when: minutesAgo(196),
    notification: true,
  },
  {
    id: 'third',
    text: 'Daniel Lee shared Marketing Strategy.pptx with you',
    fileId: 'strategy',
    when: minutesAgo(1650),
    notification: true,
    read: true,
  },
];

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

function useWorkspaceState() {
  const { route, page, section, query } = useRoute();
  const [authStatus, setAuthStatus] = useState<AuthStatus>('loading');
  const [session, setSession] = useState<Session | null>(null);
  const [pendingSettingsFlow, setPendingSettingsFlow] = useState<string | null>(null);
  const [items, setItems] = useStored('items', sampleItems);
  const [members, setMembers] = useStored('members', people);
  const [prefs, setPrefs] = useStored('preferences', defaultPreferences);
  const prefsRef = useRef(prefs);
  const settingsQueue = useRef<Promise<void>>(Promise.resolve());
  const [admin, setAdmin] = useStored('admin', defaultAdmin);
  const [activity, setActivity] = useStored('activity', initialActivity);
  const [collapsed, setCollapsed] = useStored('collapsed', false);
  const [drawer, setDrawer] = useState(false);
  const [modal, setModal] = useState<Modal | null>(null);
  const [dark, setDark] = useState(false);
  const currentUser = members.find((person) => person.id === 'me') ?? members[0] ?? people[0];
  const publicView =
    authStatus !== 'authenticated' || page === 'login' || page === 'register' || page === 'registration';
  const active = useMemo(() => items.filter((i) => !isDeleted(i, items)), [items]);
  const recent = useMemo(() => active.filter((i) => !i.color && i.opened).sort(byRecent), [active]);
  const currentFolder = page === 'folder' ? active.find((i) => i.id === section && i.color) : undefined;
  const usage = totalBytes(items.filter((i) => i.owner === 'me'));
  const capacity = Number(admin.quota) * GB;
  const statusPercent = Math.min(100, Math.round((usage / capacity) * 100));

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

  const syncCurrentUser = useCallback(async () => {
    const [userResult, settingsResult] = await Promise.allSettled([
      getCurrentUser(),
      getCurrentUserSettings(),
    ]);

    if (userResult.status === 'fulfilled') {
      const user = userResult.value;
      setMembers((list) =>
        list.map((person, index) => {
          const isCurrent = person.id === 'me' || (index === 0 && !list.some((item) => item.id === 'me'));
          if (!isCurrent) return person;
          const name = user.name?.trim();
          const avatar = avatarImageSrc(user.avatar);
          if ((!name || person.name === name) && person.avatar === avatar) return person;
          return {
            ...person,
            ...(name ? { name } : {}),
            avatar,
          };
        }),
      );
    }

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
  }, [setMembers, setPrefs]);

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

  function openItem(item: Item) {
    if (item.color && !item.trash) {
      go('folder', item.id);
      return;
    }
    if (!item.trash) update([item.id], { opened: Date.now() });
    setModal({ kind: 'preview', id: item.id });
  }

  function toggle(item: Item, field: 'starred' | 'pinned') {
    update([item.id], { [field]: !item[field] });
    const msg =
      field === 'starred'
        ? item.starred
          ? 'Removed from Starred'
          : 'Added to Starred'
        : item.pinned
          ? 'Folder unpinned'
          : 'Folder pinned';
    toast.success(msg);
  }

  function restore(ids: string[]) {
    setItems((list) => {
      const parents = list.filter((i) => ids.includes(i.id)).flatMap((i) => ancestors(i, list).map((p) => p.id));
      const restoring = new Set([...parents, ...ids]);
      const result = [...list];
      list.forEach((item, index) => {
        if (!item.trash || !restoring.has(item.id)) return;
        const name = uniqueName(item.name, item.parent, result);
        result[index] = { ...item, name, trash: undefined };
      });
      return result;
    });
    setModal(null);
    const message = ids.length > 1 ? `${ids.length} items restored` : 'Item restored';
    addLog(message, ids[0]);
    toast.success(message);
  }

  function trash(ids: string[]) {
    update(ids, { trash: Date.now() });
    setModal(null);
    if (currentFolder && ids.includes(currentFolder.id)) {
      if (currentFolder.parent) go('folder', currentFolder.parent);
      else go('files');
    }
    const label = ids.length > 1 ? `${ids.length} items` : items.find((i) => i.id === ids[0])?.name;
    const message = `Moved ${label} to Trash`;
    addLog(message);
    toast.success(message, { action: { label: 'Undo', onClick: () => restore(ids) } });
  }

  async function purge(ids: string[]) {
    const removed = nestedItems(ids, items);
    const blobs = removed.filter((i) => i.uploaded).map((i) => i.id);
    try {
      if (blobs.length) await delMany(blobs);
      const deletedIds = new Set(removed.map((i) => i.id));
      setItems((list) => list.filter((i) => !deletedIds.has(i.id)));
      setModal(null);
      const message = `Permanently deleted ${ids.length === 1 ? '1 item' : ids.length + ' items'}`;
      addLog(message);
      toast.success(message);
    } catch {
      toast.error('Could not remove those files. Try again.');
    }
  }

  function downloadItems(chosen: Item[]) {
    return download(chosen, active);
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
    prefsRef.current = prefs;
  }, [prefs]);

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
    setModal(previewId ? { kind: 'preview', id: previewId } : null);
    document.getElementById('workspace')?.scrollTo(0, 0);
  }, [route]);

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

  // Uploaded files are local. The short queue simulates indexing in the UI.
  useEffect(() => {
    const queued = items.filter((i) => i.indexAt);
    if (!queued.length) return;
    const next = Math.min(...queued.map((i) => i.indexAt!));
    const timer = window.setTimeout(
      () => {
        const ready = queued.filter((i) => i.indexAt! <= Date.now());
        if (ready.length) {
          setItems((list) =>
            list.map((i) => (i.indexAt && i.indexAt <= Date.now() ? { ...i, indexAt: undefined } : i)),
          );
          const message = ready.length === 1 ? `${ready[0].name} is ready` : `${ready.length} files are ready`;
          addLog(`${message} for AI Search`, ready[0].id, prefs.indexUpdates);
        }
      },
      Math.max(0, next - Date.now()) + 30,
    );
    return () => window.clearTimeout(timer);
  }, [items, setItems, addLog, prefs.indexUpdates]);

  return {
    page,
    section,
    query,
    route,
    go,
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
    setAdmin,
    activity,
    setActivity,
    addLog,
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
