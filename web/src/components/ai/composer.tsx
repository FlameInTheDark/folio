import { useEffect, useMemo, useRef, useState, type Ref, type RefObject } from 'react';
import { ArrowUp, Check, ChevronDown, Files, FolderOpen, MessageCircle, Paperclip, Search, X } from 'lucide-react';
import { FileIcon } from '@/components/graphics';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { searchFiles } from '@/lib/file-api';
import { fileItemToItem, humanSize, type Item } from '@/lib/files';
import type { Mode } from '@/lib/conversation';
import { useWorkspace } from '@/lib/workspace';

const MAX_LENGTH = 4000;
const LIST_LIMIT = 40;

function clipboardFile(data: DataTransfer | null): File | undefined {
  if (!data) return undefined;
  const files = Array.from(data.files ?? []);
  if (files.length) return files[0];
  for (const item of Array.from(data.items ?? [])) {
    if (item.kind !== 'file') continue;
    const file = item.getAsFile();
    if (file) return file;
  }
  return undefined;
}

function namedPastedFile(file: File): File {
  if (file.name.trim()) return file;
  const type = file.type.toLowerCase();
  const extension =
    type === 'image/png'
      ? 'png'
      : type === 'image/jpeg'
        ? 'jpg'
        : type === 'image/webp'
          ? 'webp'
          : type === 'image/gif'
            ? 'gif'
            : 'bin';
  return new File([file], `pasted-${Date.now()}.${extension}`, { type: file.type || 'application/octet-stream' });
}

function ScopePicker({ scope, onChange }: { scope?: Item; onChange: (scope?: Item) => void }) {
  const { active, recent } = useWorkspace();
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState('');
  const [found, setFound] = useState<Item[]>([]);
  const term = filter.trim();

  // Only opened folders are known here, so the server fills in the rest.
  useEffect(() => {
    setFound([]);
    if (!open || term.length < 2) return;
    let current = true;
    const timer = window.setTimeout(() => {
      searchFiles({ q: term, limit: 15 })
        .then((response) => {
          if (current)
            setFound(
              (response.items ?? [])
                .filter((file) => file.id)
                .map((file) =>
                  fileItemToItem(
                    { id: file.id, name: file.name, size_bytes: file.size_bytes, mime_type: file.mime_type },
                    '',
                  ),
                ),
            );
        })
        .catch(() => undefined);
    }, 200);
    return () => {
      current = false;
      window.clearTimeout(timer);
    };
  }, [open, term]);

  const entries = useMemo(() => {
    const list = term
      ? [...active.filter((item) => item.name.toLowerCase().includes(term.toLowerCase())), ...found]
      : [...(scope ? [scope] : []), ...active.filter((item) => item.color), ...recent, ...active];
    return [...new Map(list.map((item) => [item.id, item])).values()].slice(0, LIST_LIMIT);
  }, [active, recent, found, scope, term]);

  function choose(item?: Item) {
    onChange(item);
    setOpen(false);
  }

  return (
    <div className="composer-scope">
      <Popover
        open={open}
        onOpenChange={(next) => {
          setFilter('');
          setOpen(next);
        }}
      >
        <PopoverTrigger asChild>
          <button type="button" aria-label={`Look in: ${scope?.name ?? 'All files'}`}>
            {scope ? <FileIcon item={scope} size={17} /> : <FolderOpen size={16} />}
            <span className="truncate">{scope?.name ?? 'All files'}</span>
            <ChevronDown size={14} />
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-[min(320px,calc(100vw-24px))] p-0" sideOffset={8} collisionPadding={10}>
          <div className="scope-filter">
            <Search size={16} />
            <input
              aria-label="Find a file or folder"
              placeholder="Find a file or folder"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
          </div>
          <div className="scope-list">
            {!term && (
              <button type="button" onClick={() => choose()}>
                <Files size={18} />
                <span className="flex-1">All files</span>
                {!scope && <Check size={15} />}
              </button>
            )}
            {entries.map((item) => (
              <button key={item.id} type="button" onClick={() => choose(item)}>
                <FileIcon item={item} size={19} />
                <span className="min-w-0 flex-1 truncate">{item.name}</span>
                {scope?.id === item.id && <Check size={15} />}
              </button>
            ))}
            {term && !entries.length && <p>No files or folders match.</p>}
          </div>
        </PopoverContent>
      </Popover>
      {scope && (
        <button type="button" className="icon-btn size-6" onClick={() => onChange()} aria-label="Look in all files instead">
          <X size={14} />
        </button>
      )}
    </div>
  );
}

export function Composer({
  ref,
  mode,
  onModeChange,
  text,
  onTextChange,
  scope,
  onScopeChange,
  reference,
  onReferenceChange,
  busy,
  disabledReason,
  onSubmit,
  onStop,
}: {
  ref: RefObject<HTMLTextAreaElement | null>;
  mode: Mode;
  onModeChange: (mode: Mode) => void;
  text: string;
  onTextChange: (text: string) => void;
  scope?: Item;
  onScopeChange: (scope?: Item) => void;
  reference?: File;
  onReferenceChange: (file?: File) => void;
  busy: boolean;
  disabledReason?: string;
  onSubmit: () => void;
  onStop: () => void;
}) {
  const chat = mode === 'chat';
  const picker = useRef<HTMLInputElement>(null);
  const canSubmit = Boolean(text.trim() || (!chat && reference));
  useEffect(() => {
    const input = ref.current;
    if (!input) return;
    input.style.height = 'auto';
    input.style.height = `${input.scrollHeight}px`;
  }, [ref, text]);

  return (
    <form
      className="composer"
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit();
      }}
      onPaste={(event) => {
        if (chat) return;
        const file = clipboardFile(event.clipboardData);
        if (!file) return;
        event.preventDefault();
        onReferenceChange(namedPastedFile(file));
      }}
    >
      <textarea
        ref={ref as Ref<HTMLTextAreaElement>}
        value={text}
        rows={1}
        maxLength={MAX_LENGTH}
        aria-label={chat ? 'Ask a question' : 'Describe a file'}
        placeholder={
          chat
            ? 'Ask anything about your files'
            : reference
              ? 'Optional: add words to narrow the search'
              : 'Describe what you are looking for'
        }
        onChange={(event) => onTextChange(event.target.value)}
        onKeyDown={(event) => {
          if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return;
          event.preventDefault();
          onSubmit();
        }}
      />
      {!chat && reference && (
        <div className="composer-attachment">
          <Paperclip size={15} />
          <span className="min-w-0 flex-1 truncate" title={reference.name}>
            {reference.name}
          </span>
          <small>{humanSize(reference.size)}</small>
          <button
            type="button"
            className="icon-btn size-6"
            aria-label={`Remove ${reference.name}`}
            onClick={() => onReferenceChange(undefined)}
          >
            <X size={14} />
          </button>
        </div>
      )}
      <div className="composer-actions">
        <div className="segmented" role="radiogroup" aria-label="What to do">
          <button type="button" role="radio" aria-checked={chat} onClick={() => onModeChange('chat')}>
            <MessageCircle size={15} /> Chat
          </button>
          <button type="button" role="radio" aria-checked={!chat} onClick={() => onModeChange('files')}>
            <Search size={15} /> Find files
          </button>
        </div>
        {!chat && (
          <>
            <input
              ref={picker}
              className="hidden"
              type="file"
              aria-label="Choose a reference file"
              onChange={(event) => {
                const file = event.currentTarget.files?.[0];
                if (file) onReferenceChange(file);
                event.currentTarget.value = '';
              }}
            />
            <button
              type="button"
              className={reference ? 'composer-attach active' : 'composer-attach'}
              aria-label={reference ? 'Change reference file' : 'Attach a reference file'}
              title="Attach or paste a reference file to find similar files"
              onClick={() => picker.current?.click()}
            >
              <Paperclip size={16} />
            </button>
          </>
        )}
        <ScopePicker scope={scope} onChange={onScopeChange} />
        {text.length > MAX_LENGTH - 400 && (
          <span className="composer-count">{MAX_LENGTH - text.length} left</span>
        )}
        {busy && chat ? (
          <button type="button" className="composer-send stop" aria-label="Stop" title="Stop" onClick={onStop}>
            <span />
          </button>
        ) : (
          <button
            type="submit"
            className="composer-send"
            aria-label={chat ? 'Send' : 'Search'}
            title={disabledReason}
            disabled={!canSubmit || busy || Boolean(disabledReason)}
          >
            <ArrowUp size={20} />
          </button>
        )}
      </div>
    </form>
  );
}
