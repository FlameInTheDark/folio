import { useCallback, useEffect, useRef, useState } from 'react';
import { ArrowDown, ArrowUpRight, FileText, MessageCircle, PanelLeft, Plus, Search, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import { Composer } from '@/components/ai/composer';
import { conversationTitle, HistoryPanel, type HistoryPanelProps } from '@/components/ai/history-panel';
import { Turn } from '@/components/ai/turn';
import { Empty } from '@/components/common';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet';
import {
  chatApiError,
  deleteAllChatConversations,
  deleteChatConversation,
  getChatStatus,
  listChatConversations,
  renameChatConversation,
  type ChatConversation,
  type ChatStatus,
  type ChatTurn,
} from '@/lib/chat';
import { scopeToItem, snapshotToItem, useConversation, type Mode, type ThreadTurn } from '@/lib/conversation';
import { getFilesByIDs, getFoldersByIDs } from '@/lib/file-api';
import { category, fileItemToItem, folderItemToItem, type Item } from '@/lib/files';
import { useMediaQuery } from '@/lib/media';
import { navigate } from '@/lib/navigation';
import { useStored } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import './ai.css';

interface Suggestion {
  text: string;
  scope?: Item;
}

function suggestionsFor(mode: Mode, scope: Item | undefined, recent: Item[]): Suggestion[] {
  if (mode === 'files')
    return [
      { text: 'Documents about the project plan' },
      { text: 'Photos taken outdoors' },
      { text: 'Anything that mentions a budget' },
    ];
  if (scope)
    return scope.color
      ? [{ text: 'Summarize this folder' }, { text: 'What is the newest file here?' }, { text: 'What are these files about?' }]
      : [{ text: 'Summarize this file' }, { text: 'What are the key points?' }, { text: 'Where is this file stored?' }];
  const latest = recent.find((item) => ['Document', 'PDF', 'Presentation', 'Spreadsheet'].includes(category(item)));
  return [
    latest ? { text: `Summarize ${latest.name}`, scope: latest } : { text: 'Summarize my most recent file' },
    { text: 'What did I work on recently?' },
    { text: 'Which files mention a budget?' },
  ];
}

async function findItem(id: string): Promise<Item | undefined> {
  const [files, folders] = await Promise.all([getFilesByIDs([id]), getFoldersByIDs([id])]);
  if (files[0]) return fileItemToItem(files[0], '');
  if (folders[0]) return folderItemToItem(folders[0], '');
  return undefined;
}

export function AIPage() {
  const { section, query, active, recent, prefs, admin, systemAdmin, go, setItems } = useWorkspace();
  const mode: Mode = section === 'files' ? 'files' : 'chat';
  const routeId = query.get('c') ?? '';
  const routeFile = query.get('file') ?? '';
  const routeQuestion = query.get('q') ?? '';
  const compact = useMediaQuery('(max-width: 1080px)');
  const [sidebar, setSidebar] = useStored('ai-sidebar', true);
  const [drawer, setDrawer] = useState(false);
  const [scope, setScope] = useState<Item | undefined>();
  const [reference, setReference] = useState<File | undefined>();
  const [text, setText] = useState('');
  const [status, setStatus] = useState<ChatStatus | null>(null);
  const [conversations, setConversations] = useState<ChatConversation[] | null>(null);
  const [historyError, setHistoryError] = useState('');
  const [following, setFollowing] = useState(true);
  const scroller = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLTextAreaElement>(null);
  const handledRoute = useRef('');

  const loadHistory = useCallback(async () => {
    if (!prefs.aiHistory) return;
    try {
      const [files, chats] = await Promise.all([listChatConversations(100, 'files'), listChatConversations(100, 'chat')]);
      setConversations(
        [...files, ...chats].sort((a, b) => Date.parse(b.updated_at ?? '') - Date.parse(a.updated_at ?? '')),
      );
      setHistoryError('');
    } catch (error) {
      setHistoryError(chatApiError(error, 'Could not load history.'));
    }
  }, [prefs.aiHistory]);

  const rememberFiles = useCallback(
    (files: NonNullable<ChatTurn['results']>) => {
      const usable = files.filter((file) => file.id);
      if (!usable.length) return;
      setItems((list) => {
        const known = new Map(list.map((item) => [item.id, item]));
        for (const file of usable) known.set(file.id!, snapshotToItem(file, known.get(file.id!)));
        return [...known.values()];
      });
    },
    [setItems],
  );

  const thread = useConversation({
    saveHistory: prefs.aiHistory,
    onFiles: rememberFiles,
    onChanged: () => void loadHistory(),
  });
  const { turns, conversationId, idRef, busy, loading, load, reset, send, drop, updateConfirmation } = thread;
  const chat = mode === 'chat';
  const chatOff = chat && status && !status.available ? status.reason || 'Chat is unavailable right now.' : '';

  useEffect(() => void loadHistory(), [loadHistory]);
  useEffect(() => {
    getChatStatus()
      .then(setStatus)
      .catch(() => undefined);
  }, []);

  // Keeps the address in step with the open conversation, so reloading or sharing the tab returns to it.
  useEffect(() => {
    if (!conversationId || conversationId === routeId) return;
    const address = `/ai/${mode}?c=${conversationId}`;
    handledRoute.current = address;
    window.history.replaceState(null, '', `#${address}`);
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    // Only a new id matters here; the route effect below handles navigation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conversationId]);

  useEffect(() => {
    const address = `/ai/${mode}?${query}`;
    if (address === handledRoute.current) return;
    handledRoute.current = address;
    setDrawer(false);
    if (routeId) {
      if (routeId === idRef.current) return;
      setFollowing(true);
      load(routeId)
        .then((loaded) => {
          const latest = loaded[loaded.length - 1];
          if (latest) setScope(active.find((item) => item.id === latest.scope?.node_id) ?? scopeToItem(latest.scope));
        })
        .catch((error) => {
          toast.error(chatApiError(error, 'Could not open this conversation.'));
          navigate('ai', mode);
        });
      return;
    }
    reset();
    setScope(undefined);
    if (!routeFile && !routeQuestion) {
      input.current?.focus();
      return;
    }
    void (async () => {
      const target = routeFile
        ? (active.find((item) => item.id === routeFile) ?? (await findItem(routeFile).catch(() => undefined)))
        : await Promise.resolve(undefined);
      if (handledRoute.current !== address) return;
      setScope(target);
      if (routeFile && !target) toast.error('That file is no longer available.');
      else if (routeQuestion) ask(routeQuestion, target);
      else input.current?.focus();
    })();
    // Runs once per address; everything else is read as it is at that moment.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, routeId, routeFile, routeQuestion]);

  useEffect(() => {
    const box = scroller.current;
    if (box && following) box.scrollTop = box.scrollHeight;
  }, [turns, following]);

  function ask(question: string, target = scope, as = mode) {
    const trimmed = question.trim();
    const attachment = as === 'files' ? reference : undefined;
    if ((!trimmed && !attachment) || busy) return;
    if (as === 'chat' && chatOff) {
      toast.error(chatOff);
      return;
    }
    setText('');
    setReference(undefined);
    setFollowing(true);
    void send(trimmed, { mode: as, scope: target, reference: attachment });
  }

  function startNew(next: Mode = mode) {
    setDrawer(false);
    reset();
    setScope(undefined);
    setReference(undefined);
    handledRoute.current = `/ai/${next}?`;
    navigate('ai', next);
    requestAnimationFrame(() => input.current?.focus());
  }

  function changeMode(next: Mode) {
    if (next === mode) return;
    // A conversation is either a chat or a search, so switching starts a new one. What was typed stays.
    reset();
    setReference(undefined);
    handledRoute.current = `/ai/${next}?`;
    navigate('ai', next);
    requestAnimationFrame(() => input.current?.focus());
  }

  const askAgain = useRef<(turn: ThreadTurn) => void>(() => undefined);
  askAgain.current = (turn) => {
    if (turn.status !== 'completed') drop(turn.key);
    ask(turn.question ?? '', active.find((item) => item.id === turn.scope?.node_id) ?? scopeToItem(turn.scope));
  };
  const onAskAgain = useCallback((turn: ThreadTurn) => askAgain.current(turn), []);
  const onEdit = useCallback((turn: ThreadTurn) => {
    setText(turn.question ?? '');
    requestAnimationFrame(() => {
      const field = input.current;
      field?.focus();
      field?.setSelectionRange(field.value.length, field.value.length);
    });
  }, []);
  const onAskInChat = useCallback(
    (turn: ThreadTurn) =>
      navigate('ai', 'chat', {
        q: turn.question ?? '',
        ...(turn.scope?.node_id ? { file: turn.scope.node_id } : {}),
      }),
    [],
  );

  if (!admin.ai)
    return (
      <Empty
        icon={Sparkles}
        title="AI search is off"
        message={systemAdmin ? 'You can turn it on in the admin panel.' : 'An administrator of this workspace can turn it on.'}
      >
        {systemAdmin && (
          <Button className="mt-2" onClick={() => go('admin', 'ai')}>
            Open AI settings
          </Button>
        )}
      </Empty>
    );

  const historyProps: HistoryPanelProps = {
    conversations,
    error: historyError,
    enabled: prefs.aiHistory,
    activeId: conversationId,
    onOpen: (id, target) => {
      setDrawer(false);
      navigate('ai', target, { c: id });
    },
    onRename: async (id, title) => {
      try {
        const renamed = await renameChatConversation(id, title);
        setConversations((list) => list?.map((item) => (item.id === id ? { ...item, title: renamed.title } : item)) ?? null);
      } catch (error) {
        toast.error(chatApiError(error, 'Could not rename this conversation.'));
      }
    },
    onDelete: async (id) => {
      try {
        await deleteChatConversation(id);
        setConversations((list) => list?.filter((item) => item.id !== id) ?? null);
        if (idRef.current === id) startNew();
        toast.success('Deleted');
      } catch (error) {
        toast.error(chatApiError(error, 'Could not delete this conversation.'));
      }
    },
    onClear: async () => {
      try {
        await deleteAllChatConversations();
        setConversations([]);
        startNew();
        toast.success('History cleared');
      } catch (error) {
        toast.error(chatApiError(error, 'Could not clear your history.'));
      }
    },
    onRetry: () => void loadHistory(),
    onEnable: () => go('settings', 'preferences'),
  };

  const newLabel = chat ? 'New chat' : 'New search';
  const panel = (
    <div className="ai-sidebar-inner">
      <Button variant="outline" className="w-full justify-start shadow-none" onClick={() => startNew()}>
        <Plus /> {newLabel}
      </Button>
      <HistoryPanel {...historyProps} />
    </div>
  );
  const current = conversations?.find((item) => item.id === conversationId);
  const title = current ? conversationTitle(current) : turns[0]?.question || newLabel;
  const composer = (
    <Composer
      ref={input}
      mode={mode}
      onModeChange={changeMode}
      text={text}
      onTextChange={setText}
      scope={scope}
      onScopeChange={setScope}
      reference={reference}
      onReferenceChange={setReference}
      busy={busy}
      disabledReason={chatOff}
      onSubmit={() => ask(text)}
      onStop={thread.stop}
    />
  );

  return (
    <div className="ai-page">
      {!compact && sidebar && <aside className="ai-sidebar">{panel}</aside>}
      {compact && (
        <Sheet open={drawer} onOpenChange={setDrawer}>
          <SheetContent side="left" className="w-[min(300px,88vw)] gap-0 p-0 pt-12" aria-describedby={undefined}>
            <SheetTitle className="sr-only">History</SheetTitle>
            {panel}
          </SheetContent>
        </Sheet>
      )}

      <section className="ai-main">
        <header className="ai-header">
          <button
            type="button"
            className="icon-btn size-9"
            aria-label={!compact && sidebar ? 'Hide history' : 'Show history'}
            aria-expanded={compact ? drawer : sidebar}
            onClick={() => (compact ? setDrawer(true) : setSidebar(!sidebar))}
          >
            <PanelLeft size={18} />
          </button>
          <h1>{turns.length || loading ? title : ''}</h1>
          {(compact || !sidebar) && (
            <button type="button" className="icon-btn size-9" aria-label={newLabel} title={newLabel} onClick={() => startNew()}>
              <Plus size={19} />
            </button>
          )}
        </header>

        {loading ? (
          <div className="ai-loading" aria-busy="true" aria-label="Opening conversation">
            <span />
            <span />
            <span />
          </div>
        ) : turns.length ? (
          <>
            <div
              ref={scroller}
              className="thread"
              role="log"
              aria-label="Conversation"
              onScroll={(event) => {
                const box = event.currentTarget;
                setFollowing(box.scrollHeight - box.scrollTop - box.clientHeight < 60);
              }}
            >
              <div className="ai-column">
                {turns.map((turn, index) => (
                  <Turn
                    key={turn.key}
                    turn={turn}
                    last={index === turns.length - 1}
                    busy={busy}
                    onAskAgain={onAskAgain}
                    onEdit={onEdit}
                    onAskInChat={onAskInChat}
                    onConfirmationResolved={updateConfirmation}
                  />
                ))}
              </div>
            </div>
            <div className="ai-bottom">
              {!following && (
                <button type="button" className="jump-latest" onClick={() => setFollowing(true)}>
                  <ArrowDown size={15} /> Latest
                </button>
              )}
              <div className="ai-column">
                {composer}
                <p className="ai-footnote">
                  {chatOff || (chat ? 'Answers can be wrong. Check the sources.' : 'Finds files by meaning, not just by name.')}
                </p>
              </div>
            </div>
          </>
        ) : (
          <div className="ai-start">
            <div className="ai-column">
              <img src="/media/spark.png" alt="" width={72} height={72} />
              <h2>{chat ? 'What would you like to know?' : 'What are you looking for?'}</h2>
              {chatOff && (
                <p className="ai-unavailable" role="status">
                  {chatOff}
                  {systemAdmin && (
                    <button type="button" className="text-btn" onClick={() => go('admin', 'ai')}>
                      Open AI settings
                    </button>
                  )}
                </p>
              )}
              {composer}
              <div className="ai-suggestions">
                {suggestionsFor(mode, scope, recent).map((suggestion) => (
                  <button
                    key={suggestion.text}
                    type="button"
                    disabled={busy || Boolean(chatOff)}
                    onClick={() => {
                      if (suggestion.scope) setScope(suggestion.scope);
                      ask(suggestion.text, suggestion.scope ?? scope);
                    }}
                  >
                    {suggestion.scope ? <FileText size={16} /> : chat ? <MessageCircle size={16} /> : <Search size={16} />}
                    <span className="min-w-0 flex-1 truncate">{suggestion.text}</span>
                    <ArrowUpRight size={16} />
                  </button>
                ))}
              </div>
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
