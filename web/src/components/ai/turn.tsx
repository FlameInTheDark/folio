import { memo, useEffect, useMemo, useState } from 'react';
import {
  CalendarDays,
  Check,
  ChevronDown,
  CircleAlert,
  Clock3,
  Copy,
  FileText,
  FolderOpen,
  HardDrive,
  History,
  LoaderCircle,
  MessageCircle,
  Pencil,
  RotateCcw,
  Search,
  Star,
  type LucideIcon,
} from 'lucide-react';
import { ChatFilesContext, chatMarkdownComponents } from '@/components/chat-file-embed';
import { FileContextMenu, FileMenu } from '@/components/file-menu';
import { FileIcon } from '@/components/graphics';
import { Markdown } from '@/components/markdown';
import { Button } from '@/components/ui/button';
import { chatApiError, resolveChatConfirmation, type ChatTurn, type ToolConfirmation } from '@/lib/chat';
import { toast } from 'sonner';
import { scopeToItem, snapshotToItem, type ThreadTurn } from '@/lib/conversation';
import { ancestors, category, fileCount, humanSize, timeAgo, type Item } from '@/lib/files';
import { copyText, usePreviewUrl } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';

type Tool = NonNullable<ChatTurn['tool_calls']>[number];

function describeStep(tool: Tool, nameOf: (id?: string) => string | undefined): { icon: LucideIcon; text: string } {
  const args = tool.arguments ?? {};
  const running = tool.status === 'running';
  const query = args.query ? ` “${args.query}”` : '';
  switch (tool.name) {
    case 'rag_search':
      return { icon: Search, text: `${running ? 'Reading files about' : 'Read files about'}${query || ' your question'}` };
    case 'search_files':
      return { icon: Search, text: `${running ? 'Looking for' : 'Looked for'}${query || ' files'}` };
    case 'list_folder':
      return {
        icon: FolderOpen,
        text: `${running ? 'Opening' : 'Opened'} ${args.folder_id ? (nameOf(args.folder_id) ?? 'a folder') : 'My files'}`,
      };
    case 'read_file':
      return { icon: FileText, text: `${running ? 'Reading' : 'Read'} ${nameOf(args.file_id) ?? 'a file'}` };
    case 'get_file_details':
      return {
        icon: FileText,
        text: `${running ? 'Checking' : 'Checked'} the details of ${nameOf(args.file_id) ?? 'an item'}`,
      };
    case 'list_recent_files':
      return { icon: History, text: `${running ? 'Checking' : 'Checked'} recent files${query && ` for${query}`}` };
    case 'list_starred':
      return { icon: Star, text: `${running ? 'Checking' : 'Checked'} starred items${query && ` for${query}`}` };
    case 'get_storage_usage':
      return { icon: HardDrive, text: `${running ? 'Checking' : 'Checked'} your storage` };
    case 'load_skill':
      return { icon: FileText, text: `${running ? 'Loading' : 'Loaded'} skill${args.name ? ` “${args.name}”` : ''}` };
    case 'load_skill_file':
      return { icon: FileText, text: `${running ? 'Reading' : 'Read'} skill file${args.path ? ` ${args.path}` : ''}` };
    case 'list_calendars':
      return { icon: CalendarDays, text: `${running ? 'Checking' : 'Checked'} your calendars` };
    case 'list_calendar_events':
      return { icon: CalendarDays, text: `${running ? 'Checking' : 'Checked'} calendar events` };
    case 'search_calendar_events':
      return { icon: Search, text: `${running ? 'Searching' : 'Searched'} calendar${query}` };
    case 'get_calendar_event':
      return { icon: CalendarDays, text: `${running ? 'Reading' : 'Read'} event details` };
    case 'create_calendar_event':
      return { icon: CalendarDays, text: `${running ? 'Creating' : 'Created'} calendar event` };
    case 'update_calendar_event':
      return { icon: CalendarDays, text: `${running ? 'Updating' : 'Updated'} calendar event` };
    case 'delete_calendar_event':
      if (tool.confirmation) {
        switch (tool.confirmation.status) {
          case 'pending':
            return { icon: CalendarDays, text: 'Waiting for confirmation to delete calendar event' };
          case 'cancelled':
            return { icon: CalendarDays, text: 'Cancelled calendar event deletion' };
          case 'failed':
            return { icon: CalendarDays, text: 'Could not delete calendar event' };
          default:
            return { icon: CalendarDays, text: 'Deleted calendar event' };
        }
      }
      return { icon: CalendarDays, text: `${running ? 'Deleting' : 'Deleted'} calendar event` };
    case 'duplicate_calendar_event':
      return { icon: CalendarDays, text: `${running ? 'Duplicating' : 'Duplicated'} calendar event` };
    case 'create_calendar':
      return { icon: CalendarDays, text: `${running ? 'Creating' : 'Created'} calendar` };
    case 'update_calendar':
      return { icon: CalendarDays, text: `${running ? 'Updating' : 'Updated'} calendar` };
    case 'delete_calendar':
      if (tool.confirmation) {
        switch (tool.confirmation.status) {
          case 'pending':
            return { icon: CalendarDays, text: 'Waiting for confirmation to delete calendar' };
          case 'cancelled':
            return { icon: CalendarDays, text: 'Cancelled calendar deletion' };
          case 'failed':
            return { icon: CalendarDays, text: 'Could not delete calendar' };
          default:
            return { icon: CalendarDays, text: 'Deleted calendar' };
        }
      }
      return { icon: CalendarDays, text: `${running ? 'Deleting' : 'Deleted'} calendar` };
    case 'find_free_time':
      return { icon: Clock3, text: `${running ? 'Finding' : 'Found'} free time` };
    default:
      return { icon: Search, text: (tool.name ?? 'Working').replace(/_/g, ' ') };
  }
}

function seconds(ms: number) {
  const total = Math.max(1, Math.round(ms / 1000));
  return total < 60 ? `${total} s` : `${Math.floor(total / 60)} min ${total % 60} s`;
}

function Elapsed({ since }: { since?: number }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  const passed = now - (since ?? now);
  return passed < 3000 ? null : <span className="tabular-nums">{seconds(passed)}</span>;
}

function Steps({ turn, nameOf }: { turn: ThreadTurn; nameOf: (id?: string) => string | undefined }) {
  const [open, setOpen] = useState(false);
  const streaming = turn.status === 'streaming';
  const tools = turn.tool_calls ?? [];
  const waiting = streaming && !turn.answer;
  if (!tools.length && !waiting) return null;
  const duration = turn.usage?.total_duration_ms;
  return (
    <div className="turn-steps">
      {!streaming && (
        <button type="button" className="turn-steps-toggle" aria-expanded={open} onClick={() => setOpen(!open)}>
          {tools.length} step{tools.length === 1 ? '' : 's'}
          {duration ? ` in ${seconds(duration)}` : ''}
          <ChevronDown size={14} className={cn('transition-transform', open && 'rotate-180')} />
        </button>
      )}
      {(streaming || open) && (
        <ol>
          {tools.map((tool, index) => {
            const { icon: Icon, text } = describeStep(tool, nameOf);
            const failed = tool.status === 'error';
            return (
              <li key={tool.id ?? index} className={cn(failed && 'failed')}>
                {tool.status === 'running' && streaming ? (
                  <LoaderCircle size={15} className="animate-spin" />
                ) : failed ? (
                  <CircleAlert size={15} />
                ) : (
                  <Icon size={15} />
                )}
                <span className="line-clamp-any">
                  {text}
                  {tool.summary && tool.status !== 'running' && <small>{failed ? 'Did not work' : tool.summary}</small>}
                </span>
              </li>
            );
          })}
          {waiting && !tools.some((tool) => tool.status === 'running') && (
            <li className="thinking">
              <LoaderCircle size={15} className="animate-spin" />
              <span>
                {turn.stage === 'queued' ? 'Waiting for another answer to finish' : 'Thinking'}
                <small>
                  <Elapsed since={turn.startedAt} />
                </small>
              </span>
            </li>
          )}
        </ol>
      )}
    </div>
  );
}

function ConfirmationCard({
  tool,
  disabled,
  onResolved,
}: {
  tool: Tool;
  disabled?: boolean;
  onResolved: (confirmation: ToolConfirmation, summary?: string, toolStatus?: string) => void;
}) {
  const confirmation = tool.confirmation;
  const [busy, setBusy] = useState<'confirm' | 'cancel' | null>(null);
  if (!confirmation?.id) return null;
  const pending = confirmation.status === 'pending';

  async function decide(action: 'confirm' | 'cancel') {
    if (!confirmation?.id || busy) return;
    setBusy(action);
    try {
      const result = await resolveChatConfirmation(confirmation.id, action);
      const updated = result.confirmation ?? {
        ...confirmation,
        status: 'failed',
        message: 'The server returned an invalid confirmation response.',
      };
      onResolved(updated, result.summary, result.tool_status);
      if (updated.status === 'failed') {
        toast.error(updated.message || 'The action could not be completed.');
      } else if (action === 'confirm' && updated.status === 'confirmed') {
        toast.success(updated.message || result.summary || 'Done');
      }
    } catch (error) {
      const message = chatApiError(error, 'This confirmation has expired or could not be completed.');
      onResolved({ ...confirmation, status: 'failed', message }, tool.summary, 'error');
      toast.error(message);
    } finally {
      setBusy(null);
    }
  }

  if (!pending) {
    const failed = confirmation.status === 'failed';
    const confirmed = confirmation.status === 'confirmed';
    return (
      <div className={cn('turn-confirmation', 'resolved', failed && 'failed', confirmed && 'confirmed')}>
        {confirmed ? <Check size={16} /> : failed ? <CircleAlert size={16} /> : <CalendarDays size={16} />}
        <span>{confirmation.message || (confirmation.status === 'cancelled' ? 'Cancelled.' : tool.summary || 'Done.')}</span>
      </div>
    );
  }

  return (
    <div className="turn-confirmation" role="group" aria-label="Confirm action">
      <div className="turn-confirmation-heading">
        <span className="turn-confirmation-icon">
          <CalendarDays size={17} />
        </span>
        <div>
          <strong>
            {confirmation.action || 'Confirm action'}
            {confirmation.title ? `: ${confirmation.title}` : ''}
          </strong>
          {confirmation.detail && <p>{confirmation.detail}</p>}
        </div>
      </div>
      <div className="turn-confirmation-actions">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={disabled || busy !== null}
          onClick={() => void decide('cancel')}
        >
          {busy === 'cancel' && <LoaderCircle size={15} className="animate-spin" />}
          Cancel
        </Button>
        <Button
          type="button"
          variant="destructive"
          size="sm"
          disabled={disabled || busy !== null}
          onClick={() => void decide('confirm')}
        >
          {busy === 'confirm' && <LoaderCircle size={15} className="animate-spin" />}
          {confirmation.kind?.startsWith('delete_') ? 'Delete' : 'Confirm'}
        </Button>
      </div>
    </div>
  );
}

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      onClick={() => {
        void copyText(text, 'Answer copied');
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1600);
      }}
    >
      {copied ? <Check size={15} /> : <Copy size={15} />}
      Copy
    </button>
  );
}

const SHOWN_SOURCES = 4;

function SourceChips({ items }: { items: Item[] }) {
  const { openItem } = useWorkspace();
  const [all, setAll] = useState(false);
  if (!items.length) return null;
  const shown = all ? items : items.slice(0, SHOWN_SOURCES);
  return (
    <div className="turn-sources" aria-label="Sources">
      <span>Sources</span>
      {shown.map((item) => (
        <FileContextMenu item={item} key={item.id}>
          <button type="button" className="source-chip" title={item.name} onClick={() => openItem(item)}>
            <FileIcon item={item} size={16} />
            <span className="truncate">{item.name}</span>
          </button>
        </FileContextMenu>
      ))}
      {items.length > shown.length && (
        <button type="button" className="source-chip" onClick={() => setAll(true)}>
          {items.length - shown.length} more
        </button>
      )}
    </div>
  );
}

function ResultPreview({ item }: { item: Item }) {
  const preview = usePreviewUrl(item);
  const [failed, setFailed] = useState(false);
  return (
    <span className="result-preview">
      {preview && !failed ? (
        <img src={preview} alt="" loading="lazy" onError={() => setFailed(true)} />
      ) : (
        <FileIcon item={item} size={27} />
      )}
    </span>
  );
}

function formatTimestamp(value: number) {
  const total = Math.max(0, Math.floor(value));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  return hours > 0
    ? `${hours}:${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
    : `${minutes}:${String(seconds).padStart(2, '0')}`;
}

function SearchResults({ items }: { items: Item[] }) {
  const { active, openItem, prefs } = useWorkspace();
  const [limit, setLimit] = useState(8);
  return (
    <div className="search-results">
      {items.slice(0, limit).map((item) => {
        const path = ancestors(item, active)
          .map((parent) => parent.name)
          .join(' / ');
        return (
          <FileContextMenu item={item} key={item.id}>
            <div className="search-result">
              <button
                type="button"
                onClick={() =>
                  openItem(item, item.searchTimestamp === undefined ? undefined : { timestamp: item.searchTimestamp })
                }
              >
                <ResultPreview item={item} />
                <span className="min-w-0 flex-1">
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="truncate font-[545]">{item.name}</span>
                    {item.searchTimestamp !== undefined && (
                      <span className="search-result-timestamp">at {formatTimestamp(item.searchTimestamp)}</span>
                    )}
                  </span>
                  <span className="block truncate text-[13px] text-muted-foreground">
                    {[path, category(item), humanSize(item.size), timeAgo(item.modified, prefs.timezone)]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                </span>
              </button>
              <FileMenu item={item} />
            </div>
          </FileContextMenu>
        );
      })}
      {items.length > limit && (
        <button type="button" className="search-more" onClick={() => setLimit(items.length)}>
          Show {items.length - limit} more
        </button>
      )}
    </div>
  );
}

export const Turn = memo(function Turn({
  turn,
  last,
  busy,
  onAskAgain,
  onEdit,
  onAskInChat,
  onConfirmationResolved,
}: {
  turn: ThreadTurn;
  last: boolean;
  busy: boolean;
  onAskAgain: (turn: ThreadTurn) => void;
  onEdit: (turn: ThreadTurn) => void;
  onAskInChat: (turn: ThreadTurn) => void;
  onConfirmationResolved: (
    turnKey: string,
    confirmation: ToolConfirmation,
    summary?: string,
    toolStatus?: string,
  ) => void;
}) {
  const { active } = useWorkspace();
  const chat = turn.mode === 'chat';
  const streaming = turn.status === 'streaming';
  const answer = turn.answer ?? '';
  const snapshots = chat ? turn.citations : turn.results;
  const files = useMemo(() => {
    const known = new Map(active.map((item) => [item.id, item]));
    return (snapshots ?? [])
      .filter((file) => Boolean(file.id))
      .map((file) => snapshotToItem(file, known.get(file.id!)));
  }, [snapshots, active]);
  const embeds = useMemo(() => new Map(files.map((item) => [item.id, item])), [files]);
  const scope = active.find((item) => item.id === turn.scope?.node_id) ?? scopeToItem(turn.scope);
  const nameOf = (id?: string) =>
    id ? (embeds.get(id)?.name ?? active.find((item) => item.id === id)?.name) : undefined;
  const confirmations = (turn.tool_calls ?? []).filter((tool) => Boolean(tool.confirmation?.id));

  return (
    <article className="turn">
      <div className="turn-question">
        <div>
          {scope && (
            <span className="turn-scope">
              <FileIcon item={scope} size={14} />
              <span className="truncate">{scope.name}</span>
            </span>
          )}
          {turn.question}
        </div>
        {last && !busy && (
          <button type="button" className="icon-btn" aria-label="Edit question" title="Edit question" onClick={() => onEdit(turn)}>
            <Pencil size={15} />
          </button>
        )}
      </div>

      {chat ? (
        <div className="turn-answer">
          <Steps turn={turn} nameOf={nameOf} />
          {answer && (
            <div className={cn('ai-answer', streaming && 'streaming')}>
              <ChatFilesContext.Provider value={embeds}>
                <Markdown text={answer} components={chatMarkdownComponents} />
              </ChatFilesContext.Provider>
            </div>
          )}
          {confirmations.map((tool) => (
            <ConfirmationCard
              key={tool.confirmation?.id ?? tool.id}
              tool={tool}
              disabled={streaming}
              onResolved={(confirmation, summary, toolStatus) =>
                onConfirmationResolved(turn.key, confirmation, summary, toolStatus)
              }
            />
          ))}
          {turn.status === 'cancelled' && <p className="turn-note">You stopped this answer.</p>}
          {!streaming && <SourceChips items={files} />}
        </div>
      ) : (
        <div className="turn-answer">
          {streaming ? (
            <p className="turn-note flex items-center gap-2">
              <LoaderCircle size={16} className="animate-spin" /> Searching your files
            </p>
          ) : turn.status === 'failed' ? null : files.length ? (
            <>
              <h2 className="turn-heading">{fileCount(files.length)} found</h2>
              <SearchResults items={files} />
            </>
          ) : (
            <>
              <h2 className="turn-heading">No matching files</h2>
              <p className="turn-note">
                Try other words{scope ? ', or search all files instead of just this one place' : ''}. Only indexed files
                can be found this way.
              </p>
            </>
          )}
        </div>
      )}

      {turn.status === 'failed' && (
        <div className="turn-error" role="alert">
          <CircleAlert size={17} />
          <span className="min-w-0 flex-1">{turn.error || 'Something went wrong.'}</span>
          {last && (
            <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => onAskAgain(turn)}>
              Try again
            </Button>
          )}
        </div>
      )}

      {!streaming && turn.status !== 'failed' && (
        <div className={cn('turn-actions', last && 'visible')}>
          {chat && answer && <CopyButton text={answer} />}
          {chat && last && (
            <button type="button" disabled={busy} onClick={() => onAskAgain(turn)}>
              <RotateCcw size={15} /> Ask again
            </button>
          )}
          {!chat && (
            <button type="button" disabled={busy} onClick={() => onAskInChat(turn)}>
              <MessageCircle size={15} /> Ask about this in chat
            </button>
          )}
        </div>
      )}
    </article>
  );
});
