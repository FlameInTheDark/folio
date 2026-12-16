import { useState, type KeyboardEvent } from 'react';
import { ArrowRight, CornerDownLeft, MessageCircle, Search, Sparkles } from 'lucide-react';
import { DialogContent, DialogTitle } from './ui/dialog';
import { FileIcon } from './graphics';
import { FileContextMenu } from './file-menu';
import { cn } from '@/utils/cn';
import { useWorkspace } from '@/lib/workspace';
import { ancestors, byRecent } from '@/lib/files';

export function QuickSearch() {
  const { go, active, openItem, admin, recent } = useWorkspace();
  const [value, setValue] = useState('');
  const [cursor, setCursor] = useState(0);
  const query = value.trim().toLowerCase();
  const results = query
    ? active
        .filter((item) => query.split(/\s+/).every((word) => item.name.toLowerCase().includes(word)))
        .sort(byRecent)
    : recent.slice(0, 5);
  const actions = admin.ai ? ['files', 'chat'] : [];
  const count = results.length + actions.length;
  function choose(index: number) {
    if (results[index]) openItem(results[index]);
    else if (actions[index - results.length])
      go('ai', actions[index - results.length], query ? { q: value.trim() } : undefined);
  }
  function key(event: KeyboardEvent<HTMLInputElement>) {
    if (!count) return;
    if (event.key === 'Enter') choose(cursor);
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      event.preventDefault();
      const next = (cursor + (event.key === 'ArrowUp' ? -1 : 1) + count) % count;
      setCursor(next);
      document.getElementById(`quick-option-${next}`)?.scrollIntoView({ block: 'nearest' });
    }
  }
  function itemProps(i: number) {
    return {
      id: `quick-option-${i}`,
      className: cn(
        'flex w-full items-center gap-3 rounded-md px-3 py-2.5 text-left text-sm',
        cursor === i ? 'bg-muted' : 'hover:bg-muted',
      ),
      onClick: () => choose(i),
      onMouseMove: () => setCursor(i),
    };
  }
  return (
    <DialogContent
      className="top-[min(15dvh,140px)] max-h-[79dvh]! translate-y-0 gap-0 overflow-hidden! p-0 sm:max-w-[590px]"
      aria-describedby={undefined}
    >
      <DialogTitle className="sr-only">Search files and folders</DialogTitle>
      <div className="flex items-center gap-3 border-b px-5">
        <Search size={20} className="text-muted-foreground" />
        <input
          className="h-[64px] min-w-0 flex-1 pr-6 text-base outline-none"
          value={value}
          onChange={(e) => {
            setValue(e.target.value);
            setCursor(0);
          }}
          onKeyDown={key}
          aria-label="Search by name"
          placeholder="Search files and folders..."
        />
      </div>
      <div className="max-h-[52dvh] overflow-auto p-2">
        <div className="px-3 py-2 text-xs font-medium text-muted-foreground">
          {query ? 'Matching names' : 'Recently opened'}
        </div>
        {results.map((item, i) => (
          <FileContextMenu item={item} key={item.id}>
            <button {...itemProps(i)}>
              <FileIcon item={item} size={23} />
              <span className="min-w-0 flex-1 truncate font-[520]">{item.name}</span>
              <span className="max-w-[30%] truncate text-xs text-muted-foreground">
                {ancestors(item, active)
                  .map((p) => p.name)
                  .join(' / ') || 'My files'}
              </span>
              {cursor === i && <CornerDownLeft size={14} className="text-muted-foreground" />}
            </button>
          </FileContextMenu>
        ))}
        {!results.length && (
          <p className="px-3 py-4 text-sm text-muted-foreground">
            {query ? 'No names match your search.' : 'No recently opened files.'}
          </p>
        )}
      </div>
      {admin.ai && (
        <div className="border-t p-2">
          {actions.map((mode, i) => (
            <button key={mode} {...itemProps(i + results.length)}>
              {mode === 'files' ? (
                <Sparkles size={18} className="text-primary" />
              ) : (
                <MessageCircle size={18} className="text-primary" />
              )}
              <span className="min-w-0 flex-1 truncate">
                {mode === 'files' ? 'Search file contents with AI' : 'Ask AI about your files'}
                {value.trim() && `: ${value.trim()}`}
              </span>
              <ArrowRight size={16} className="text-muted-foreground" />
            </button>
          ))}
        </div>
      )}
    </DialogContent>
  );
}
