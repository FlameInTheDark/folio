import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { motion } from 'framer-motion';
import { toast } from 'sonner';
import {
  ArrowUp,
  ArrowUpRight,
  Check,
  ChevronDown,
  Copy,
  Files,
  FolderOpen,
  History,
  MessageCircle,
  Plus,
  Search,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import { FileContextMenu, FileMenu } from '@/components/file-menu';
import { Empty } from '@/components/common';
import { FileIcon } from '@/components/graphics';
import { Markdown } from '@/components/markdown';
import { ChatFilesContext, chatMarkdownComponents } from '@/components/chat-file-embed';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  fileCount,
  fileItemToItem,
  folderItemToItem,
  humanSize,
  timeAgo,
  type Item,
} from '@/lib/files';
import { getFilesByIDs, getFoldersByIDs } from '@/lib/file-api';
import {
  chatApiError,
  deleteChatConversation,
  getChatConversation,
  getChatStatus,
  listChatConversations,
  searchChatFiles,
  streamChatMessage,
  type ChatConversation,
  type ChatStatus,
  type ChatTurn,
  type RequestHistoryTurn,
  type RequestScope,
} from '@/lib/chat';
import { copyText, usePreviewUrl } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import './ai.css';

type Mode = 'files' | 'chat';

const suggestions: Record<Mode, string[]> = {
  files: ['Find documents about the project plan', 'Show me images I uploaded recently', 'Find files related to a budget'],
  chat: ['What files do I have?', 'Summarize my most recent file', 'What files mention a budget?'],
};

const toolLabels: Record<string, string> = {
  search_files: 'Searching files',
  list_folder: 'Listing folder',
  get_file_details: 'Reading file details',
  read_file: 'Reading file',
  list_recent_files: 'Checking recent files',
  list_starred: 'Checking starred items',
  get_storage_usage: 'Checking storage usage',
};

function Spark({ big = false }: { big?: boolean }) {
  return (
    <motion.img
      src="/media/spark.png"
      alt=""
      className={big ? 'size-[94px] max-sm:size-[72px]' : 'size-8'}
      initial={{ scale: 0.85, rotate: -16 }}
      animate={{ scale: 1, rotate: 0 }}
      transition={{ type: 'spring', bounce: 0.35, duration: 0.72 }}
    />
  );
}

function fallbackScope(scope?: ChatTurn['scope']): Item | undefined {
  if (!scope?.node_id) return undefined;
  const file = scope.kind === 'file';
  return {
    id: scope.node_id,
    name: scope.name || (file ? 'Selected file' : 'Selected folder'),
    parent: '',
    size: 0,
    owner: 'me',
    modified: 0,
    color: file ? undefined : 'apricot',
    icon: file ? undefined : 'folder',
    remote: true,
  };
}

function snapshotToItem(file: NonNullable<ChatTurn['results']>[number], previous?: Item): Item {
  if (!file.id) {
    return {
      id: '',
      name: file.name ?? 'Unknown file',
      parent: previous?.parent ?? '',
      size: file.size_bytes ?? 0,
      owner: previous?.owner ?? 'me',
      modified: Date.parse(file.uploaded_at ?? '') || 0,
      remote: true,
    };
  }
  return fileItemToItem(
    {
      id: file.id,
      name: file.name,
      size_bytes: file.size_bytes,
      mime_type: file.mime_type,
      index_status: file.index_status as never,
      modified_at: file.uploaded_at,
    },
    previous?.parent ?? '',
    previous,
  );
}

function scopeRequest(scope?: Item): RequestScope | undefined {
  if (!scope) return undefined;
  return scope.color ? { folder_id: scope.id } : { file_id: scope.id };
}

function scopeSnapshot(scope?: Item): ChatTurn['scope'] | undefined {
  if (!scope) return undefined;
  return { node_id: scope.id, kind: scope.color ? 'folder' : 'file', name: scope.name };
}

function SearchScope({ scope, change, options }: { scope?: Item; change: (id: string) => void; options: Item[] }) {
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState('');
  const merged = scope && !options.some((item) => item.id === scope.id) ? [...options, scope] : options;
  const entries = merged.filter((item) => item.name.toLowerCase().includes(filter.trim().toLowerCase()));
  function select(id: string) {
    change(id);
    setOpen(false);
    setFilter('');
  }
  return (
    <div className="composer-scope">
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <button
            className="text-btn min-w-0 rounded-md px-1.5 py-2 text-[13px]"
            aria-label={`Choose search scope: ${scope?.name ?? 'All files'}`}
          >
            {scope ? <FileIcon item={scope} size={17} /> : <FolderOpen size={16} />}
            <span className="truncate">{scope?.name ?? 'All files'}</span>
            <ChevronDown size={14} />
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-72 overflow-hidden p-0" sideOffset={8} collisionPadding={10}>
          <div className="flex items-center gap-2 border-b px-4 text-muted-foreground">
            <Search size={16} />
            <input
              className="h-12 min-w-0 flex-1 text-foreground outline-none"
              aria-label="Filter context files"
              placeholder="Find a file or folder"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
          </div>
          <div className="max-h-[min(300px,40dvh)] overflow-auto p-1.5">
            {!filter && (
              <button
                onClick={() => select('')}
                className="flex w-full items-center gap-2.5 rounded-md p-2.5 text-left hover:bg-muted"
              >
                <Files size={18} />
                All files{!scope && <Check size={15} className="ml-auto text-primary" />}
              </button>
            )}
            {entries.map((item) => (
              <button
                key={item.id}
                className="flex w-full items-center gap-2.5 rounded-md p-2.5 text-left hover:bg-muted"
                onClick={() => select(item.id)}
              >
                <FileIcon item={item} size={19} />
                <span className="truncate">{item.name}</span>
                {scope?.id === item.id && <Check size={15} className="ml-auto text-primary" />}
              </button>
            ))}
            {!entries.length && <p className="p-4 text-center text-muted-foreground">No matching files</p>}
          </div>
        </PopoverContent>
      </Popover>
      {scope && (
        <button className="icon-btn size-5" onClick={() => select('')} aria-label="Remove context">
          <X size={14} />
        </button>
      )}
    </div>
  );
}

function ConversationHistory({
  histories,
  activeId,
  loading,
  error,
  enabled,
  load,
  remove,
}: {
  histories: Record<Mode, ChatConversation[]>;
  activeId?: string;
  loading: boolean;
  error: string;
  enabled: boolean;
  load: (id: string, mode: Mode) => void;
  remove: (id: string, mode: Mode) => void;
}) {
  const [open, setOpen] = useState(false);
  const sections: { mode: Mode; title: string; empty: string }[] = [
    { mode: 'chat', title: 'Chats', empty: 'No chats yet.' },
    { mode: 'files', title: 'Searches', empty: 'No searches yet.' },
  ];
  const total = histories.chat.length + histories.files.length;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" aria-label="History">
          <History className="size-[17px]" />
          <span className="max-[500px]:hidden">History</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" sideOffset={6} collisionPadding={12} className="w-[min(336px,94vw)] p-2">
        <h3 className="border-b px-2.5 py-2">History</h3>
        <div className="ai-history py-1">
          {!enabled && (
            <p className="p-5 text-center text-muted-foreground">History is off in Preferences.</p>
          )}
          {enabled && loading && !total && (
            <p className="p-5 text-center text-muted-foreground">Loading history...</p>
          )}
          {enabled && error && !total && (
            <p className="p-5 text-center text-muted-foreground">{error}</p>
          )}
          {enabled && (total > 0 || (!loading && !error)) &&
            sections.map((section) => (
              <section key={section.mode} className="ai-history-section">
                <h4 className="ai-history-heading">{section.title}</h4>
                {!histories[section.mode].length ? (
                  <p className="px-2.5 pb-2 text-[13px] text-muted-foreground">{section.empty}</p>
                ) : (
                  histories[section.mode].map((conversation) => {
                    if (!conversation.id) return null;
                    const updated = Date.parse(conversation.updated_at ?? '') || 0;
                    return (
                      <div
                        key={conversation.id}
                        className={`flex items-center gap-1 rounded-md px-1 hover:bg-muted${
                          activeId === conversation.id ? ' bg-muted' : ''
                        }`}
                      >
                        <button
                          className="min-w-0 flex-1 p-2 text-left"
                          onClick={() => {
                            load(conversation.id!, section.mode);
                            setOpen(false);
                          }}
                        >
                          <span className="block truncate font-medium">
                            {conversation.title ||
                              conversation.last_question ||
                              (section.mode === 'files' ? 'New search' : 'New chat')}
                          </span>
                          <span className="text-xs text-muted-foreground">{timeAgo(updated)}</span>
                        </button>
                        <button
                          className="icon-btn"
                          aria-label={`Delete ${section.mode === 'chat' ? 'chat' : 'search'}`}
                          onClick={() => remove(conversation.id!, section.mode)}
                        >
                          <Trash2 size={15} />
                        </button>
                      </div>
                    );
                  })
                )}
              </section>
            ))}
        </div>
      </PopoverContent>
    </Popover>
  );
}

function ResultGraphic({ item }: { item: Item }) {
  const preview = usePreviewUrl(item);
  const [failed, setFailed] = useState(false);
  return preview && !failed ? (
    <img
      src={preview}
      alt=""
      className="h-10 w-14 shrink-0 rounded-sm object-cover"
      onError={() => setFailed(true)}
    />
  ) : (
    <FileIcon item={item} size={27} />
  );
}

function Sources({ items, chat }: { items: Item[]; chat: boolean }) {
  const { active, openItem } = useWorkspace();
  const [limit, setLimit] = useState(5);
  return (
    <div className="result-list mt-3">
      {items.slice(0, limit).map((item) => {
        const folder = active.find((p) => p.id === item.parent);
        return (
          <FileContextMenu item={item} key={item.id}>
            <div className="flex items-center gap-2 py-1">
              <button
                className="flex min-w-0 flex-1 items-center gap-3 py-2.5 text-left hover:text-brand-text"
                onClick={() => openItem(item)}
              >
                {chat ? <FileIcon item={item} size={21} /> : <ResultGraphic item={item} />}
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-[545]">{item.name}</span>
                  {!chat && (
                    <span className="mt-1 block truncate text-xs text-muted-foreground">
                      {folder?.name ?? 'My files'} &middot; {humanSize(item.size)}
                    </span>
                  )}
                </span>
                {chat ? (
                  <ArrowUpRight size={16} className="text-muted-foreground" />
                ) : (
                  <span className="hidden text-[13px] text-muted-foreground sm:inline">
                    {timeAgo(item.modified)}
                  </span>
                )}
              </button>
              {!chat && <FileMenu item={item} />}
            </div>
          </FileContextMenu>
        );
      })}
      {items.length > limit && (
        <button
          className="border-t py-3 text-[13px] font-medium text-brand-text"
          onClick={() => setLimit(limit + 10)}
        >
          Show more files ({items.length - limit})
        </button>
      )}
    </div>
  );
}

function ToolActivity({ turn }: { turn: ChatTurn }) {
  const tools = turn.tool_calls ?? [];
  if (!tools.length) return null;
  return (
    <div className="ai-tool-activity" aria-live="polite">
      {tools.map((tool) => {
        const running = tool.status === 'running';
        const failed = tool.status === 'error';
        return (
          <div key={tool.id ?? tool.name} className={`ai-tool-row${failed ? ' is-error' : ''}`}>
            <span className={`ai-tool-dot${running ? ' is-running' : failed ? ' is-error' : ''}`} />
            <span className="ai-tool-name">{toolLabels[tool.name ?? ''] ?? tool.name ?? 'Working'}</span>
            {tool.summary && <span className="ai-tool-summary">.. {tool.summary}</span>}
          </div>
        );
      })}
    </div>
  );
}

function Exchange({
  turn,
  active,
  busy,
  onRetry,
}: {
  turn: ChatTurn;
  active: Item[];
  busy: boolean;
  onRetry?: () => void;
}) {
  const chat = turn.mode === 'chat';
  const lookup = new Map(active.map((item) => [item.id, item]));
  const scope = turn.scope?.node_id
    ? (lookup.get(turn.scope.node_id) ?? fallbackScope(turn.scope))
    : undefined;
  const snapshots = (chat ? turn.citations : turn.results) ?? [];
  const sources = snapshots
    .map((file) => {
      if (!file.id) return undefined;
      return lookup.get(file.id) ?? snapshotToItem(file);
    })
    .filter((item): item is Item => Boolean(item?.id));
  const [sourcesOpen, setSourcesOpen] = useState(false);
  const streaming = turn.status === 'streaming';
  const answer = turn.answer ?? '';
  const showCopy = chat && answer.trim() && !streaming;
  const embedItems = new Map(sources.map((item) => [item.id, item]));
  return (
    <div>
      <div className="user-query">
        {scope && (
          <span className="mb-1 flex items-center gap-1.5 text-xs text-muted-foreground">
            <FileIcon item={scope} size={15} />
            {scope.name}
          </span>
        )}
        {turn.question}
      </div>
      <motion.div
        className="ai-response"
        initial={{ opacity: 0, y: 5 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.28 }}
      >
        <Spark />
        <div className="min-w-0 flex-1">
          <div className="mb-2 flex items-center justify-between md:min-h-8">
            <span className="font-semibold">
              {chat ? 'Folio AI' : sources.length ? `Found ${fileCount(sources.length)}` : 'No files found'}
            </span>
            {showCopy && (
              <button className="icon-btn size-6" aria-label="Copy answer" onClick={() => copyText(answer)}>
                <Copy size={15} />
              </button>
            )}
          </div>
          {chat && (
            <>
              <ToolActivity turn={turn} />
              {answer ? (
                <div className="ai-answer">
                  <ChatFilesContext.Provider value={embedItems}>
                    <Markdown text={answer} components={chatMarkdownComponents} />
                  </ChatFilesContext.Provider>
                  {streaming && <span className="ai-stream-cursor" aria-hidden="true" />}
                </div>
              ) : streaming ? (
                <p className="ai-thinking">
                  <span className="ai-thinking-dot" />
                  <span className="ai-thinking-dot" />
                  <span className="ai-thinking-dot" />
                </p>
              ) : null}
              {turn.status === 'failed' && (
                <div className="ai-turn-error" role="alert">
                  <span>{turn.error || 'Unable to generate a response.'}</span>
                  {onRetry && (
                    <button className="text-btn text-[13px] font-medium" onClick={onRetry} disabled={busy}>
                      Retry
                    </button>
                  )}
                </div>
              )}
              {turn.status === 'cancelled' && <p className="ai-cancelled">Generation stopped.</p>}
            </>
          )}
          {!chat && !sources.length && (
            <p className="text-muted-foreground">
              Try describing the file differently or widen the search scope to all files.
            </p>
          )}
          {chat && sources.length > 0 && (
            <div className="chat-sources">
              <button
                type="button"
                className="chat-sources-toggle"
                aria-expanded={sourcesOpen}
                onClick={() => setSourcesOpen((open) => !open)}
              >
                <span>Sources</span>
                <span className="chat-sources-count">{sources.length}</span>
                <ChevronDown
                  size={16}
                  className={sourcesOpen ? 'rotate-180 transition-transform' : 'transition-transform'}
                />
              </button>
              {sourcesOpen && <Sources items={sources} chat={chat} />}
            </div>
          )}
          {!chat && !!sources.length && <Sources items={sources} chat={chat} />}
        </div>
      </motion.div>
    </div>
  );
}

export function AIPage() {
  const { section, query, active, prefs, admin, systemAdmin, go, setItems } = useWorkspace();
  const fileParam = query.get('file') || '';
  const qParam = query.get('q') || '';
  const [mode, setMode] = useState<Mode>(section === 'chat' ? 'chat' : 'files');
  const [scope, setScope] = useState<Item | undefined>(undefined);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [turns, setTurns] = useState<ChatTurn[]>([]);
  const [activeId, setActiveId] = useState<string | undefined>(undefined);
  const [histories, setHistories] = useState<Record<Mode, ChatConversation[]>>({ files: [], chat: [] });
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState('');
  const [status, setStatus] = useState<ChatStatus | null>(null);
  const [streamError, setStreamError] = useState('');
  const [streamStage, setStreamStage] = useState('');
  const [loadingConversation, setLoadingConversation] = useState(false);
  const scroll = useRef<HTMLDivElement>(null);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const streamController = useRef<AbortController | null>(null);
  const runIdRef = useRef(0);
  const routeKeyRef = useRef('');

  const started = turns.length > 0;
  const chat = mode === 'chat';
  const chatReady = !status || Boolean(status.available);
  const options = useMemo(() => active, [active]);
  const scopeOptions = useMemo(
    () => (scope && !options.some((item) => item.id === scope.id) ? [...options, scope] : options),
    [options, scope],
  );
  const prompts = scope
    ? scope.color
      ? ['Summarize this folder', 'Show the largest file', 'How many files are in this folder?']
      : ['Summarize this file', 'Who owns this file?', 'Where is this file?']
    : suggestions[mode];

  const refreshHistory = useCallback(async () => {
    if (!prefs.aiHistory) {
      setHistories({ files: [], chat: [] });
      setHistoryError('');
      return;
    }
    setHistoryLoading(true);
    setHistoryError('');
    try {
      const [files, chat] = await Promise.all([
        listChatConversations(50, 'files'),
        listChatConversations(50, 'chat'),
      ]);
      setHistories({ files, chat });
    } catch (error) {
      setHistoryError(chatApiError(error, 'Could not load history.'));
    } finally {
      setHistoryLoading(false);
    }
  }, [prefs.aiHistory]);

  useEffect(() => {
    try {
      localStorage.removeItem('folio.v2.ai-history');
    } catch {
      /* ignore storage access errors */
    }
    let cancelled = false;
    getChatStatus()
      .then((value) => {
        if (!cancelled) setStatus(value);
      })
      .catch(() => {
        if (!cancelled) setStatus(null);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    void refreshHistory();
  }, [refreshHistory]);

  useEffect(
    () => () => {
      runIdRef.current += 1;
      streamController.current?.abort();
      streamController.current = null;
    },
    [],
  );

  const mergeSnapshots = useCallback(
    (snapshots: ChatTurn['results']) => {
      if (!snapshots?.length) return;
      setItems((prev) => {
        const next = [...prev];
        for (const snapshot of snapshots) {
          if (!snapshot.id) continue;
          const index = next.findIndex((item) => item.id === snapshot.id);
          if (index >= 0) {
            next[index] = { ...next[index], ...snapshotToItem(snapshot, next[index]) };
          } else {
            next.push(snapshotToItem(snapshot));
          }
        }
        return next;
      });
    },
    [setItems],
  );

  const mergeTurnSnapshots = useCallback(
    (turn: ChatTurn) => {
      mergeSnapshots(turn.results ?? []);
      mergeSnapshots(turn.citations ?? []);
    },
    [mergeSnapshots],
  );

  function stopStream() {
    runIdRef.current += 1;
    streamController.current?.abort();
    streamController.current = null;
  }

  function resetThread() {
    stopStream();
    setBusy(false);
    setTurns([]);
    setActiveId(undefined);
    setText('');
    setScope(undefined);
    setStreamError('');
    setStreamStage('');
    setLoadingConversation(false);
    requestAnimationFrame(() => textarea.current?.focus());
  }

  async function loadConversation(id: string, expectedMode?: Mode) {
    stopStream();
    setBusy(false);
    setStreamError('');
    setLoadingConversation(true);
    try {
      const detail = await getChatConversation(id);
      const loadedTurns = detail.turns ?? [];
      for (const turn of loadedTurns) mergeTurnSnapshots(turn);
      const last = loadedTurns[loadedTurns.length - 1];
      const conversationMode: Mode =
        detail.conversation?.mode === 'files'
          ? 'files'
          : detail.conversation?.mode === 'chat'
            ? 'chat'
            : last?.mode === 'files'
              ? 'files'
              : last?.mode === 'chat'
                ? 'chat'
                : expectedMode ?? 'chat';
      setActiveId(id);
      setTurns(loadedTurns);
      setMode(conversationMode);
      const nextScope = last?.scope?.node_id
        ? (active.find((item) => item.id === last.scope?.node_id) ?? fallbackScope(last.scope))
        : undefined;
      setScope(nextScope);
      setText('');
    } catch (error) {
      toast.error(chatApiError(error, 'Could not load this conversation.'));
    } finally {
      setLoadingConversation(false);
    }
  }

  async function removeConversation(id: string, conversationMode: Mode) {
    try {
      await deleteChatConversation(id);
      setHistories((prev) => ({
        ...prev,
        [conversationMode]: prev[conversationMode].filter((conversation) => conversation.id !== id),
      }));
      if (activeId === id) resetThread();
      toast.success(conversationMode === 'chat' ? 'Chat deleted' : 'Search deleted');
    } catch (error) {
      toast.error(chatApiError(error, 'Could not delete this conversation.'));
      void refreshHistory();
    }
  }

  function changeMode(next: string) {
    const nextMode = next as Mode;
    if (nextMode === mode || busy) return;
    stopStream();
    setMode(nextMode);
    setTurns([]);
    setActiveId(undefined);
    setStreamError('');
    setStreamStage('');
    setLoadingConversation(false);
    setText('');
  }

  function patchLastTurn(runId: number, update: (turn: ChatTurn) => ChatTurn) {
    if (runIdRef.current !== runId) return;
    setTurns((prev) => {
      if (!prev.length) return prev;
      const next = [...prev];
      next[next.length - 1] = update(next[next.length - 1]);
      return next;
    });
  }

  async function submit(
    question: string,
    overrides?: { mode?: Mode; scope?: Item; scopeId?: string; newThread?: boolean; force?: boolean },
  ) {
    const trimmed = question.trim();
    if (!trimmed || !admin.ai || (busy && !overrides?.force)) return;
    const useMode = overrides?.mode ?? mode;
    const useScope =
      overrides && 'scope' in overrides
        ? overrides.scope
        : overrides?.scopeId
          ? active.find((item) => item.id === overrides.scopeId)
          : scope;
    if (useMode === 'chat' && !chatReady) {
      toast.error(status?.reason || 'AI chat is unavailable.');
      return;
    }

    const runId = ++runIdRef.current;
    const requestScope = scopeRequest(useScope);
    const conversationId = overrides?.newThread ? undefined : activeId;

    if (useMode === 'files') {
      setBusy(true);
      setStreamError('');
      try {
        const turn = await searchChatFiles({
          conversation_id: conversationId || undefined,
          question: trimmed,
          scope: requestScope,
        });
        if (runIdRef.current !== runId) return;
        mergeTurnSnapshots(turn);
        setTurns((prev) => [...prev, turn]);
        const savedConversationId =
          turn.conversation_id && turn.conversation_id !== '0' ? turn.conversation_id : undefined;
        if (savedConversationId) setActiveId(savedConversationId);
        setText('');
        if (prefs.aiHistory) void refreshHistory();
        if (!started && textarea.current === document.activeElement) {
          requestAnimationFrame(() => textarea.current?.focus());
        }
      } catch (error) {
        if (runIdRef.current === runId) {
          toast.error(chatApiError(error, 'Could not search your files. Please try again.'));
        }
      } finally {
        if (runIdRef.current === runId) setBusy(false);
      }
      return;
    }

    if (useMode === 'chat' && status && !status.available) {
      toast.error(status.reason || 'AI chat is unavailable.');
      return;
    }

    const previousTurns = overrides?.newThread
      ? []
      : turns
          .filter((turn) => turn.status === 'completed')
          .map<RequestHistoryTurn>((turn) => ({
            mode: turn.mode,
            question: turn.question,
            answer: turn.answer,
            results: turn.results,
            citations: turn.citations,
          }));
    const placeholder: ChatTurn = {
      id: `local-${Date.now()}`,
      conversation_id: conversationId,
      mode: 'chat',
      question: trimmed,
      scope: scopeSnapshot(useScope),
      status: 'streaming',
      answer: '',
      results: [],
      citations: [],
      tool_calls: [],
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    };
    setTurns((prev) => [...prev, placeholder]);
    setBusy(true);
    setText('');
    setStreamError('');
    setStreamStage('thinking');
    const controller = new AbortController();
    streamController.current = controller;
    let pendingText = '';
    let frame = 0;
    let finished = false;

    const appendPending = () => {
      if (!pendingText) return;
      const delta = pendingText;
      pendingText = '';
      patchLastTurn(runId, (turn) => ({ ...turn, answer: `${turn.answer ?? ''}${delta}` }));
    };
    const flushPending = () => {
      if (frame) {
        cancelAnimationFrame(frame);
        frame = 0;
      }
      appendPending();
    };
    const queueToken = (delta: string) => {
      if (!delta) return;
      pendingText += delta;
      if (!frame) {
        frame = requestAnimationFrame(() => {
          frame = 0;
          appendPending();
        });
      }
    };

    try {
      await streamChatMessage(
        {
          conversation_id: conversationId || undefined,
          question: trimmed,
          scope: requestScope,
          history: prefs.aiHistory ? undefined : previousTurns,
        },
        {
          onMeta: (meta) => {
            if (meta.conversation_id && meta.persisted) {
              setActiveId(meta.conversation_id);
              patchLastTurn(runId, (turn) => ({ ...turn, conversation_id: meta.conversation_id }));
            }
          },
          onStatus: (event) => {
            if (event.stage) setStreamStage(event.stage);
          },
          onToken: (event) => {
            queueToken(event.text ?? '');
          },
          onToolCall: (event) => {
            flushPending();
            const id = event.id || `tool-${Date.now()}`;
            const name = event.name || 'tool';
            patchLastTurn(runId, (turn) => {
              const tools = [...(turn.tool_calls ?? [])];
              const index = tools.findIndex((tool) => tool.id === id);
              const entry = {
                id,
                name,
                status: event.status || 'running',
                summary: event.summary,
              };
              if (index >= 0) tools[index] = { ...tools[index], ...entry };
              else tools.push(entry);
              return { ...turn, tool_calls: tools };
            });
          },
          onToolResult: (event) => {
            const id = event.id || '';
            const name = event.name || 'tool';
            patchLastTurn(runId, (turn) => {
              const tools = [...(turn.tool_calls ?? [])];
              const index = tools.findIndex((tool) => tool.id === id);
              const entry = {
                id,
                name,
                status: event.status || 'ok',
                summary: event.summary,
              };
              if (index >= 0) tools[index] = { ...tools[index], ...entry };
              else tools.push(entry);
              return { ...turn, tool_calls: tools };
            });
          },
          onError: (event) => {
            flushPending();
            finished = true;
            const message = event.error || 'Unable to generate a response.';
            setStreamError(message);
            patchLastTurn(runId, (turn) => ({ ...turn, status: 'failed', error: message }));
          },
          onDone: (event) => {
            flushPending();
            finished = true;
            const serverTurn = event.turn;
            if (!serverTurn) return;
            mergeTurnSnapshots(serverTurn);
            patchLastTurn(runId, (turn) => ({
              ...turn,
              ...serverTurn,
              results: serverTurn.results ?? [],
              citations: serverTurn.citations ?? [],
              tool_calls: serverTurn.tool_calls ?? [],
              question: serverTurn.question || turn.question,
            }));
            if (serverTurn.conversation_id && serverTurn.conversation_id !== '0') {
              setActiveId(serverTurn.conversation_id);
            }
            setStreamError('');
          },
        },
        controller.signal,
      );
      flushPending();
      if (!finished && runIdRef.current === runId) {
        patchLastTurn(runId, (turn) =>
          turn.status === 'streaming'
            ? { ...turn, status: 'failed', error: 'The response was interrupted.' }
            : turn,
        );
      }
    } catch (error) {
      flushPending();
      if (runIdRef.current === runId) {
        if (error instanceof DOMException && error.name === 'AbortError') {
          patchLastTurn(runId, (turn) =>
            turn.status === 'streaming' ? { ...turn, status: 'cancelled' } : turn,
          );
        } else {
          const message = chatApiError(error, 'Could not get an answer. Please try again.');
          setStreamError(message);
          patchLastTurn(runId, (turn) =>
            turn.status === 'streaming' ? { ...turn, status: 'failed', error: message } : turn,
          );
          toast.error(message);
        }
      }
    } finally {
      flushPending();
      if (runIdRef.current === runId) {
        setBusy(false);
        setStreamStage('');
        if (streamController.current === controller) streamController.current = null;
        if (prefs.aiHistory) void refreshHistory();
      }
    }
  }

  useEffect(() => {
    const routeKey = `${fileParam}|${qParam}|${section}`;
    if (routeKey === routeKeyRef.current) return;
    if (!fileParam && !qParam) {
      routeKeyRef.current = routeKey;
      setMode(section === 'chat' ? 'chat' : 'files');
      return;
    }
    routeKeyRef.current = routeKey;
    let cancelled = false;
    stopStream();
    setBusy(false);
    setTurns([]);
    setActiveId(undefined);
    setText('');
    setStreamError('');
    setStreamStage('');
    setLoadingConversation(false);
    const desiredMode: Mode = section === 'files' ? 'files' : 'chat';
    setMode(desiredMode);

    void (async () => {
      let resolvedScope = fileParam ? active.find((item) => item.id === fileParam) : undefined;
      if (fileParam && !resolvedScope) {
        try {
          const [files, folders] = await Promise.all([getFilesByIDs([fileParam]), getFoldersByIDs([fileParam])]);
          if (files[0]) resolvedScope = fileItemToItem(files[0], '');
          else if (folders[0]) resolvedScope = folderItemToItem(folders[0], '');
        } catch {
          resolvedScope = undefined;
        }
      }
      if (cancelled) return;
      setScope(resolvedScope);
      if (qParam) void submit(qParam, { mode: desiredMode, scope: resolvedScope, scopeId: fileParam, newThread: true, force: true });
    })();
    return () => {
      cancelled = true;
    };
    // The route effect is keyed by URL parameters; submit uses current state.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fileParam, qParam, section]);

  useEffect(() => {
    const box = scroll.current;
    if (!box) return;
    const nearBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 180;
    if (nearBottom || turns.length <= 1) {
      box.scrollTo({ top: box.scrollHeight, behavior: 'auto' });
    }
  }, [turns, activeId]);

  useEffect(() => {
    const input = textarea.current;
    if (input) {
      input.style.height = 'auto';
      input.style.height = `${input.scrollHeight}px`;
    }
  }, [text, started, mode]);

  if (!admin.ai)
    return (
      <Empty
        icon={Sparkles}
        title="AI Search is off"
        message={
          systemAdmin
            ? 'You can enable it in the admin panel.'
            : 'Ask your system administrator to enable AI Search.'
        }
      >
        {systemAdmin && (
          <Button className="mt-2" onClick={() => go('admin', 'ai')}>
            AI settings
          </Button>
        )}
      </Empty>
    );

  function selectScope(id: string) {
    if (!id) {
      setScope(undefined);
      return;
    }
    setScope(scopeOptions.find((item) => item.id === id));
  }

  const composer = (
    <Tabs value={mode} onValueChange={changeMode} className="composer">
      <TabsContent value={mode} tabIndex={-1}>
        <textarea
          ref={textarea}
          value={text}
          rows={1}
          maxLength={4000}
          aria-label={chat ? 'Ask a question' : 'Describe a file'}
          placeholder={chat ? 'Ask a question about your files...' : 'Describe a file, topic, or phrase...'}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              void submit(text);
            }
          }}
        />
      </TabsContent>
      <div className="composer-actions">
        <TabsList className="mode-tabs shrink-0" aria-label="Response mode">
          <TabsTrigger value="files">
            <Files />
            Files
          </TabsTrigger>
          <TabsTrigger value="chat">
            <MessageCircle />
            Chat
          </TabsTrigger>
        </TabsList>
        <SearchScope scope={scope} change={selectScope} options={options} />
        {busy && streamController.current ? (
          <button className="composer-send is-stop" aria-label="Stop generating" onClick={() => streamController.current?.abort()}>
            <span className="composer-stop-mark" />
          </button>
        ) : (
          <button
            className="composer-send"
            aria-label={chat ? 'Send question' : 'Search files'}
            onClick={() => void submit(text)}
            disabled={!text.trim() || busy || (chat && !chatReady)}
          >
            <ArrowUp size={21} />
          </button>
        )}
      </div>
    </Tabs>
  );

  const lastTurn = turns[turns.length - 1];
  const lastTurnScope = lastTurn?.scope?.node_id
    ? (active.find((item) => item.id === lastTurn.scope?.node_id) ?? fallbackScope(lastTurn.scope))
    : undefined;

  return (
    <div className="page ai-page">
      <div className="page-heading">
        <h1>AI Search</h1>
        <div className="flex items-center gap-2">
          <ConversationHistory
            histories={histories}
            activeId={activeId}
            loading={historyLoading}
            error={historyError}
            enabled={prefs.aiHistory}
            load={(id, conversationMode) => void loadConversation(id, conversationMode)}
            remove={(id, conversationMode) => void removeConversation(id, conversationMode)}
          />
          <Button variant="outline" onClick={resetThread}>
            <Plus className="size-[17px]" />
            {chat ? 'New chat' : 'New search'}
          </Button>
        </div>
      </div>
      {loadingConversation ? (
        <div className="ai-column ai-start">
          <p className="text-muted-foreground">Loading conversation...</p>
        </div>
      ) : started ? (
        <>
          <div ref={scroll} className="conversation" role="log" aria-label="Search conversation">
            <div className="ai-column">
              {turns.map((turn, index) => (
                <Exchange
                  key={turn.id ?? `${activeId ?? 'local'}-${index}`}
                  turn={turn}
                  active={active}
                  busy={busy}
                  onRetry={
                    index === turns.length - 1 && turn.status === 'failed' && turn.mode === 'chat' && turn.question
                      ? () => {
                          setTurns((prev) => prev.filter((_, i) => i !== prev.length - 1));
                          void submit(turn.question ?? '', { mode: 'chat', scope: lastTurnScope });
                        }
                      : undefined
                  }
                />
              ))}
            </div>
          </div>
          <div className="ai-column ai-bottom">
            {composer}
            <p className="mt-3 text-center text-xs text-muted-foreground">
              {busy
                ? streamController.current
                  ? streamStage === 'thinking'
                    ? 'Thinking...'
                    : 'Generating answer...'
                  : 'Searching your embedded files...'
                : streamError
                  ? streamError
                  : chat
                    ? status
                      ? status.available
                        ? `AI answers use your indexed files and workspace tools${status.model ? ` (${status.model})` : ''}. Check the sources for details.`
                        : status.reason || 'Chat is unavailable.'
                      : 'AI answers use your indexed files and workspace tools. Check the sources for details.'
                    : 'Semantic search uses embeddings from your indexed files.'}
            </p>
          </div>
        </>
      ) : (
        <div className="ai-column ai-start">
          <Spark big />
          <h2>{chat ? 'What would you like to know?' : 'What would you like to find?'}</h2>
          {composer}
          <motion.div
            className="ai-suggestions"
            key={`${mode}-${scope?.id ?? ''}`}
            initial={{ opacity: 0, y: 5 }}
            animate={{ opacity: 1, y: 0 }}
          >
            {prompts.map((prompt) => (
              <button className="ai-suggestion" key={prompt} onClick={() => void submit(prompt)} disabled={busy}>
                {chat ? <MessageCircle size={16} /> : <Search size={16} />}
                <span>{prompt}</span>
                <ArrowUpRight className="ml-auto" size={16} />
              </button>
            ))}
          </motion.div>
          {chat && !chatReady && (
            <p className="mt-4 text-center text-xs text-muted-foreground">
              {status?.reason || 'AI chat is unavailable.'}
            </p>
          )}
        </div>
      )}
    </div>
  );
}
