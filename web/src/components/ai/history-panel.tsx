import { useMemo, useState, type FormEvent } from 'react';
import { MessageCircle, MoreHorizontal, Pencil, Search, Trash2, X } from 'lucide-react';
import { FormDialog } from '@/components/form-dialog';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import type { ChatConversation } from '@/lib/chat';
import type { Mode } from '@/lib/conversation';
import { DAY } from '@/lib/files';
import { cn } from '@/utils/cn';

export function conversationTitle(conversation: ChatConversation) {
  return conversation.title || conversation.last_question || (conversation.mode === 'files' ? 'Search' : 'Chat');
}

function groupLabel(updated: number) {
  const today = new Date().setHours(0, 0, 0, 0);
  if (updated >= today) return 'Today';
  if (updated >= today - DAY) return 'Yesterday';
  if (updated >= today - 7 * DAY) return 'Past week';
  if (updated >= today - 30 * DAY) return 'Past month';
  return 'Older';
}

export interface HistoryPanelProps {
  conversations: ChatConversation[] | null;
  error: string;
  enabled: boolean;
  activeId?: string;
  onOpen: (id: string, mode: Mode) => void;
  onRename: (id: string, title: string) => Promise<void>;
  onDelete: (id: string) => Promise<void>;
  onClear: () => Promise<void>;
  onRetry: () => void;
  onEnable: () => void;
}

export function HistoryPanel({
  conversations,
  error,
  enabled,
  activeId,
  onOpen,
  onRename,
  onDelete,
  onClear,
  onRetry,
  onEnable,
}: HistoryPanelProps) {
  const [filter, setFilter] = useState('');
  const [renaming, setRenaming] = useState<ChatConversation | null>(null);
  const [title, setTitle] = useState('');
  const [clearing, setClearing] = useState(false);
  const [saving, setSaving] = useState(false);

  const groups = useMemo(() => {
    const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
    const result = new Map<string, ChatConversation[]>();
    for (const conversation of conversations ?? []) {
      const text = `${conversation.title ?? ''} ${conversation.last_question ?? ''}`.toLowerCase();
      if (!words.every((word) => text.includes(word))) continue;
      const label = groupLabel(Date.parse(conversation.updated_at ?? '') || 0);
      result.set(label, [...(result.get(label) ?? []), conversation]);
    }
    return [...result];
  }, [conversations, filter]);

  async function finish(event: FormEvent, action: () => Promise<void>, close: () => void) {
    event.preventDefault();
    setSaving(true);
    await action();
    setSaving(false);
    close();
  }

  if (!enabled)
    return (
      <div className="history-empty">
        <p>History is off, so chats and searches disappear when you leave them.</p>
        <Button variant="outline" size="sm" onClick={onEnable}>
          Change in Settings
        </Button>
      </div>
    );

  return (
    <div className="history">
      <div className="history-filter">
        <Search size={15} />
        <input
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
          placeholder="Search history"
          aria-label="Search history"
        />
        {filter && (
          <button type="button" className="icon-btn size-6" aria-label="Clear search" onClick={() => setFilter('')}>
            <X size={14} />
          </button>
        )}
      </div>
      <nav className="history-list" aria-label="History">
        {groups.map(([label, items]) => (
          <section key={label}>
            <h3>{label}</h3>
            {items.map((conversation) => {
              const id = conversation.id ?? '';
              const name = conversationTitle(conversation);
              const files = conversation.mode === 'files';
              return (
                <div key={id} className={cn('history-row', id === activeId && 'active')}>
                  <button
                    type="button"
                    className="history-open"
                    aria-current={id === activeId ? 'page' : undefined}
                    title={name}
                    onClick={() => onOpen(id, files ? 'files' : 'chat')}
                  >
                    {files ? <Search size={15} /> : <MessageCircle size={15} />}
                    <span className="truncate">{name}</span>
                    <span className="sr-only">{files ? ', file search' : ', chat'}</span>
                  </button>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <button type="button" className="history-menu" aria-label={`Options for ${name}`}>
                        <MoreHorizontal size={16} />
                      </button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="start">
                      <DropdownMenuItem
                        onSelect={() => {
                          setTitle(name);
                          setRenaming(conversation);
                        }}
                      >
                        <Pencil /> Rename
                      </DropdownMenuItem>
                      <DropdownMenuItem variant="destructive" onSelect={() => void onDelete(id)}>
                        <Trash2 /> Delete
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
              );
            })}
          </section>
        ))}
        {!groups.length && (
          <div className="history-empty">
            {error ? (
              <>
                <p>{error}</p>
                <Button variant="outline" size="sm" onClick={onRetry}>
                  Try again
                </Button>
              </>
            ) : (
              <p>{!conversations ? 'Loading…' : filter ? 'Nothing matches.' : 'Your chats and searches appear here.'}</p>
            )}
          </div>
        )}
      </nav>
      {Boolean(conversations?.length) && (
        <button type="button" className="history-clear" onClick={() => setClearing(true)}>
          <Trash2 size={15} /> Clear history
        </button>
      )}

      <Dialog open={Boolean(renaming)} onOpenChange={(open) => !open && setRenaming(null)}>
        <FormDialog
          title="Rename"
          submit={saving ? 'Saving…' : 'Save'}
          disabled={saving || !title.trim()}
          onSubmit={(event) =>
            void finish(event, () => onRename(renaming?.id ?? '', title.trim()), () => setRenaming(null))
          }
        >
          <Input value={title} maxLength={80} aria-label="Name" autoFocus onChange={(event) => setTitle(event.target.value)} />
        </FormDialog>
      </Dialog>
      <Dialog open={clearing} onOpenChange={setClearing}>
        <FormDialog
          title="Clear all history?"
          description="Every chat and search is deleted from your account. Your files are not affected. This cannot be undone."
          submit={saving ? 'Clearing…' : 'Clear history'}
          disabled={saving}
          danger
          onSubmit={(event) => void finish(event, onClear, () => setClearing(false))}
        />
      </Dialog>
    </div>
  );
}
