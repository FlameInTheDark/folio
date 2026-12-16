import { useEffect, useRef, useState } from 'react';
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
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { fileCount, humanSize, indexStatus, makeId, nestedItems, timeAgo, type Item } from '@/lib/files';
import { retrieve, type ResponseData } from '@/lib/search';
import { copyText, usePreviewUrl, useStored } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import './ai.css';

type Mode = 'files' | 'chat';
type Turn = ResponseData & { question: string; mode: Mode; scope?: string };
type Thread = { id: string; updated: number; turns: Turn[] };

const suggestions: Record<Mode, string[]> = {
  files: ['Find my Q3 budget spreadsheets', 'Photos from the Italian Alps', 'Show me the brand guidelines'],
  chat: ['What is our budget for Q3?', 'When does the new website launch?', 'Summarize the latest meeting notes'],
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

function SearchScope({ scope, change, options }: { scope?: Item; change: (id: string) => void; options: Item[] }) {
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState('');
  const entries = options.filter((item) => item.name.toLowerCase().includes(filter.trim().toLowerCase()));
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
  threads,
  load,
  remove,
}: {
  threads: Thread[];
  load: (thread: Thread) => void;
  remove: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const { prefs } = useWorkspace();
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
          {!threads.length && (
            <p className="p-5 text-center text-muted-foreground">
              {prefs.aiHistory ? 'No past searches or chats yet.' : 'History is off in Preferences.'}
            </p>
          )}
          {threads.map((thread) => (
            <div key={thread.id} className="flex items-center gap-1 rounded-md px-1 hover:bg-muted">
              <button
                className="min-w-0 flex-1 p-2 text-left"
                onClick={() => {
                  load(thread);
                  setOpen(false);
                }}
              >
                <span className="block truncate font-medium">{thread.turns[0].question}</span>
                <span className="text-xs text-muted-foreground">{timeAgo(thread.updated)}</span>
              </button>
              <button className="icon-btn" aria-label="Delete conversation" onClick={() => remove(thread.id)}>
                <Trash2 size={15} />
              </button>
            </div>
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

function Exchange({ turn }: { turn: Turn }) {
  const { active } = useWorkspace();
  const chat = turn.mode === 'chat';
  const lookup = new Map(active.map((i) => [i.id, i]));
  const sources = (chat ? turn.citations : turn.ids)
    .map((id) => lookup.get(id))
    .filter((item): item is Item => !!item);
  const missing = chat && sources.length !== turn.citations.length;
  return (
    <div>
      <div className="user-query">
        {turn.scope && lookup.has(turn.scope) && (
          <span className="mb-1 flex items-center gap-1.5 text-xs text-muted-foreground">
            <FileIcon item={lookup.get(turn.scope)!} size={15} />
            {lookup.get(turn.scope)?.name}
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
            {chat && !missing && (
              <button className="icon-btn size-6" aria-label="Copy answer" onClick={() => copyText(turn.answer)}>
                <Copy size={15} />
              </button>
            )}
          </div>
          {chat && (
            <p className="line-clamp-any text-[15px] leading-[1.72] whitespace-pre-line text-ink">
              {missing ? 'These sources are no longer available.' : turn.answer}
            </p>
          )}
          {!chat && !sources.length && (
            <p className="text-muted-foreground">Try a different keyword or expand your search to all files.</p>
          )}
          {chat && sources.length > 0 && (
            <div className="mt-5 text-[13px] font-medium text-muted-foreground">Sources</div>
          )}
          {!!sources.length && <Sources items={sources} chat={chat} />}
        </div>
      </motion.div>
    </div>
  );
}

export function AIPage() {
  const { section, query, active, members, prefs, admin, go } = useWorkspace();
  const [mode, setMode] = useState<Mode>(section === 'chat' ? 'chat' : 'files');
  const [scopeId, setScope] = useState(query.get('file') || '');
  const [text, setText] = useState('');
  const [history, setHistory] = useStored<Thread[]>('ai-history', []);
  const [thread, setThread] = useState<Thread>({ id: '', updated: 0, turns: [] });
  const scroll = useRef<HTMLDivElement>(null);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const initialized = useRef(false);
  const chat = mode === 'chat';
  const started = thread.turns.length > 0;
  const options = active.filter(
    (i) =>
      i.color || (indexStatus(i) === 'Indexed' && (prefs.sharedInSearch || i.owner === 'me' || i.id === scopeId)),
  );
  const scope = options.find((i) => i.id === scopeId);
  const files = (scope ? nestedItems([scope.id], options) : options).filter((i) => !i.color);
  const prompts = scope
    ? scope.color
      ? ['Summarize this folder', 'Show the largest file', 'How many files are in this folder?']
      : ['Summarize this file', 'Who owns this file?', 'Where is this file?']
    : suggestions[mode];

  function save(value: Thread) {
    setThread(value);
    if (prefs.aiHistory) setHistory((prev) => [value, ...prev.filter((h) => h.id !== value.id)].slice(0, 30));
  }

  function submit(question: string) {
    if (!question.trim() || !admin.ai) return;
    const previous = thread.turns[thread.turns.length - 1];
    const response = retrieve(question, {
      files,
      all: active,
      people: members,
      scoped: !!scope,
      previous: previous?.scope === scope?.id ? previous?.ids : [],
    });
    const turn = { question: question.trim(), mode, scope: scope?.id, ...response };
    save({ id: thread.id || makeId(), updated: Date.now(), turns: [...thread.turns, turn] });
    if (!started && textarea.current === document.activeElement)
      requestAnimationFrame(() => textarea.current?.focus());
    setText('');
  }

  function changeMode(next: string) {
    const newMode = next as Mode;
    setMode(newMode);
    if (started)
      save({
        ...thread,
        turns: thread.turns.map((t, i) => (i === thread.turns.length - 1 ? { ...t, mode: newMode } : t)),
      });
  }

  function reset() {
    setThread({ id: '', updated: 0, turns: [] });
    setText('');
    setScope('');
    requestAnimationFrame(() => textarea.current?.focus());
  }

  function load(value: Thread) {
    const last = value.turns[value.turns.length - 1];
    setMode(last.mode);
    setScope(last.scope || '');
    setThread(value);
    setText('');
  }

  useEffect(() => {
    if (initialized.current) return;
    initialized.current = true;
    const request = query.get('q');
    if (request) submit(request);
  }, []);

  useEffect(() => {
    const box = scroll.current;
    const latest = box?.firstElementChild?.lastElementChild;
    if (box && latest)
      box.scrollTo({
        top: latest.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop - 20,
        behavior: 'smooth',
      });
  }, [thread]);

  useEffect(() => {
    const input = textarea.current;
    if (input) {
      input.style.height = 'auto';
      input.style.height = `${input.scrollHeight}px`;
    }
  }, [text, started, mode]);

  if (!admin.ai)
    return (
      <Empty icon={Sparkles} title="AI Search is off" message="You can enable it in the admin panel.">
        <Button className="mt-2" onClick={() => go('admin', 'ai')}>
          AI settings
        </Button>
      </Empty>
    );

  const composer = (
    <Tabs value={mode} onValueChange={changeMode} className="composer">
      <TabsContent value={mode} tabIndex={-1}>
        <textarea
          ref={textarea}
          value={text}
          rows={1}
          maxLength={1500}
          aria-label={chat ? 'Ask a question' : 'Describe a file'}
          placeholder={chat ? 'Ask a question about your files...' : 'Describe a file, topic, or phrase...'}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              submit(text);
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
        <SearchScope scope={scope} change={setScope} options={options} />
        <button
          className="composer-send"
          aria-label={chat ? 'Send question' : 'Search files'}
          onClick={() => submit(text)}
          disabled={!text.trim()}
        >
          <ArrowUp size={21} />
        </button>
      </div>
    </Tabs>
  );

  return (
    <div className="page ai-page">
      <div className="page-heading">
        <h1>AI Search</h1>
        <div className="flex items-center gap-2">
          <ConversationHistory
            threads={history}
            load={load}
            remove={(id) => {
              setHistory((prev) => prev.filter((h) => h.id !== id));
              if (thread.id === id) reset();
              toast.success('Removed from history');
            }}
          />
          <Button variant="outline" onClick={reset}>
            <Plus className="size-[17px]" />
            {chat ? 'New chat' : 'New search'}
          </Button>
        </div>
      </div>
      {started ? (
        <>
          <div ref={scroll} className="conversation" role="log" aria-label="Search conversation">
            <div className="ai-column">
              {thread.turns.map((turn, i) => (
                <Exchange key={`${thread.id}-${i}`} turn={turn} />
              ))}
            </div>
          </div>
          <div className="ai-column ai-bottom">
            {composer}
            <p className="mt-3 text-center text-xs text-muted-foreground">
              {chat
                ? 'Demo answers use file excerpts. Check the sources for details.'
                : `Searching ${fileCount(files.length)} in the local demo index.`}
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
            key={`${mode}-${scopeId}`}
            initial={{ opacity: 0, y: 5 }}
            animate={{ opacity: 1, y: 0 }}
          >
            {prompts.map((prompt) => (
              <button className="ai-suggestion" key={prompt} onClick={() => submit(prompt)}>
                {chat ? <MessageCircle size={16} /> : <Search size={16} />}
                <span>{prompt}</span>
                <ArrowUpRight className="ml-auto" size={16} />
              </button>
            ))}
          </motion.div>
        </div>
      )}
    </div>
  );
}
