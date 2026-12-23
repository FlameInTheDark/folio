import { useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Download,
  FileQuestion,
  FolderInput,
  LayoutGrid,
  List,
  RotateCcw,
  SlidersHorizontal,
  Star,
  Trash2,
  X,
} from 'lucide-react';
import { Button } from './ui/button';
import { Checkbox } from './ui/checkbox';
import { Label } from './ui/label';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Choice, Empty } from './common';
import { FileIcon, Portrait } from './graphics';
import { FileContextMenu, FileMenu } from './file-menu';
import { FileCard, IndexBadge } from './file-cards';
import { DAY, category, dateLabel, fileCount, humanSize, indexStatus, timeAgo, type Item } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';
import './file-list.css';

const emptyFilters = { kind: 'All types', owner: 'Anyone', date: 'Any time', status: 'All statuses' };
const dateRanges: Record<string, number> = { 'Past 24 hours': 1, 'Past 7 days': 7, 'Past 30 days': 30 };
type Column = 'name' | 'size' | 'time' | 'owner' | 'status';

export function FileList({
  items,
  heading,
  emptyMessage,
}: {
  items: Item[];
  heading?: string;
  emptyMessage?: string;
}) {
  const { active, page, members, prefs, admin, openItem, trash, restore, setModal, toggle, downloadItems } =
    useWorkspace();
  const [view, setView] = useState(prefs.view);
  const [selected, setSelected] = useState<string[]>([]);
  const [filters, setFilters] = useState(emptyFilters);
  const [filterOpen, setFilterOpen] = useState(false);
  const [sort, setSort] = useState<Column>('time');
  const [asc, setAsc] = useState(false);
  const bin = page === 'trash';
  const isRecent = page === 'recent';
  const time = (i: Item) => (bin && i.trash) || (isRecent && i.opened) || i.modified;
  const timeLabel = bin ? 'Deleted' : isRecent ? 'Last opened' : 'Last modified';
  const filterCount = (Object.keys(emptyFilters) as (keyof typeof filters)[]).filter(
    (key) => filters[key] !== emptyFilters[key],
  ).length;
  const display = items
    .filter(
      (item) =>
        (filters.kind === 'All types' || category(item) === filters.kind) &&
        (filters.date === 'Any time' || Date.now() - time(item) <= DAY * dateRanges[filters.date]) &&
        (filters.owner === 'Anyone' || filters.owner === item.owner) &&
        (filters.status === 'All statuses' || indexStatus(item) === filters.status),
    )
    .sort((a, b) => {
      const comparison =
        sort === 'size'
          ? a.size - b.size
          : sort === 'time'
            ? time(a) - time(b)
            : sort === 'status'
              ? indexStatus(a).localeCompare(indexStatus(b))
              : a[sort].localeCompare(b[sort], undefined, { numeric: true });
      return asc ? comparison : -comparison;
    });
  const chosen = display.filter((item) => selected.includes(item.id));
  const ids = chosen.map((item) => item.id);
  const canManageSelection = chosen.length > 0 && chosen.every((item) => item.owner === 'me');
  const types = Array.from(new Set(items.map((item) => category(item)))).sort();
  function select(id: string) {
    setSelected(ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id]);
  }
  function sortTitle(label: string, column: Column) {
    return (
      <button
        className="sort-title"
        onClick={() => {
          setAsc(sort === column ? !asc : column !== 'time');
          setSort(column);
        }}
      >
        {label}
        {sort === column ? (
          asc ? (
            <ArrowUp size={14} />
          ) : (
            <ArrowDown size={14} />
          )
        ) : (
          <ArrowUpDown className="sort-affordance" size={13} />
        )}
      </button>
    );
  }
  function ariaSort(column: Column) {
    return sort !== column ? undefined : asc ? ('ascending' as const) : ('descending' as const);
  }
  function filterField(
    key: keyof typeof filters,
    label: string,
    options: (string | { value: string; label: string })[],
  ) {
    return (
      <div className="field">
        <Label className="text-[13px]">{label}</Label>
        <Choice
          label={label}
          value={filters[key]}
          options={[emptyFilters[key], ...options]}
          onValueChange={(value) => {
            setFilters({ ...filters, [key]: value });
            setSelected([]);
          }}
        />
      </div>
    );
  }

  return (
    <div className="file-list">
      {ids.length ? (
        <div className="list-controls selection-actions">
          <button className="icon-btn" onClick={() => setSelected([])} aria-label="Clear selection">
            <X size={17} />
          </button>
          <span className="mr-auto text-[13px] font-medium">{ids.length} selected</span>
          {bin ? (
            <>
              <Button
                size="sm"
                variant="ghost"
                aria-label="Restore"
                onClick={() => {
                  restore(ids);
                  setSelected([]);
                }}
              >
                <RotateCcw />
                <span>Restore</span>
              </Button>
              <Button
                size="sm"
                variant="ghost"
                className="text-destructive"
                aria-label="Delete forever"
                onClick={() => setModal({ kind: 'delete', ids })}
              >
                <Trash2 />
                <span>Delete forever</span>
              </Button>
            </>
          ) : (
            <>
              <Button size="sm" variant="ghost" aria-label="Download" onClick={() => downloadItems(chosen)}>
                <Download />
                <span>Download</span>
              </Button>
              {canManageSelection && (
                <>
                  <Button size="sm" variant="ghost" aria-label="Move" onClick={() => setModal({ kind: 'move', ids })}>
                    <FolderInput />
                    <span>Move</span>
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-destructive"
                    aria-label="Move to Trash"
                    onClick={() => {
                      trash(ids);
                      setSelected([]);
                    }}
                  >
                    <Trash2 />
                    <span>Move to Trash</span>
                  </Button>
                </>
              )}
            </>
          )}
        </div>
      ) : (
        <div className="list-controls">
          {heading ? (
            <h2 className="mr-auto">{heading}</h2>
          ) : (
            <div className="mr-auto text-muted-foreground">
              {display.length} item{display.length !== 1 && 's'}
            </div>
          )}
          <Popover open={filterOpen} onOpenChange={setFilterOpen}>
            <PopoverTrigger asChild>
              <Button
                variant="outline"
                size="sm"
                className={cn('filter-trigger', filterCount && 'border-primary/40 bg-brand-light text-brand-text')}
              >
                <SlidersHorizontal size={16} />
                Filter{filterCount > 0 && ` (${filterCount})`}
              </Button>
            </PopoverTrigger>
            <PopoverContent
              align="end"
              sideOffset={8}
              collisionPadding={10}
              className="max-h-[var(--radix-popover-content-available-height)] w-[min(272px,calc(100vw-24px))] overflow-auto"
            >
              <div className="mb-4 flex items-center justify-between">
                <h3>Filters</h3>
                <button className="text-btn text-[13px]" onClick={() => setFilters(emptyFilters)}>
                  Reset all
                </button>
              </div>
              <div className="grid gap-4">
                {filterField('kind', 'File type', types)}
                {filterField(
                  'owner',
                  'Owner',
                  members.map((person) => ({ label: person.id === 'me' ? 'Me' : person.name, value: person.id })),
                )}
                {filterField('date', timeLabel, Object.keys(dateRanges))}
                {!bin &&
                  admin.ai &&
                  filterField('status', 'AI status', ['Indexed', 'Outdated', 'Indexing', 'Not indexed', 'Failed'])}
                <Button className="w-full" onClick={() => setFilterOpen(false)}>
                  Show {display.length} result{display.length !== 1 && 's'}
                </Button>
              </div>
            </PopoverContent>
          </Popover>
          <div className="display-choice" role="group" aria-label="Display">
            <button onClick={() => setView('List')} aria-label="List view" aria-pressed={view === 'List'}>
              <List size={17} />
            </button>
            <button onClick={() => setView('Grid')} aria-label="Grid view" aria-pressed={view === 'Grid'}>
              <LayoutGrid size={16} />
            </button>
          </div>
        </div>
      )}
      {!display.length ? (
        <Empty
          icon={FileQuestion}
          title={filterCount ? 'No matching files' : emptyMessage || 'No files yet'}
          message={filterCount ? 'Try another filter or clear your filters.' : undefined}
        >
          {filterCount > 0 && (
            <Button className="mt-2" variant="outline" onClick={() => setFilters(emptyFilters)}>
              Clear filters
            </Button>
          )}
        </Empty>
      ) : view === 'Grid' ? (
        <div className="asset-grid">
          {display.map((item) => (
            <FileCard
              key={item.id}
              item={item}
              recent={isRecent}
              selected={ids.includes(item.id)}
              toggleSelection={() => select(item.id)}
            />
          ))}
        </div>
      ) : (
        <div className="file-table-wrap">
          <table className="file-table">
            <thead>
              <tr>
                <th className="check-col">
                  <Checkbox
                    aria-label="Select all files"
                    checked={ids.length === display.length || (ids.length > 0 && 'indeterminate')}
                    onCheckedChange={(checked) => setSelected(checked ? display.map((i) => i.id) : [])}
                  />
                </th>
                <th aria-sort={ariaSort('name')}>{sortTitle('Name', 'name')}</th>
                <th aria-sort={ariaSort('owner')} className="owner-col">
                  {sortTitle('Owner', 'owner')}
                </th>
                <th aria-sort={ariaSort('time')} className="date-col">
                  {sortTitle(timeLabel, 'time')}
                </th>
                <th aria-sort={ariaSort('size')} className="size-col">
                  {sortTitle('Size', 'size')}
                </th>
                {!bin && admin.ai && (
                  <th aria-sort={ariaSort('status')} className="ai-col">
                    {sortTitle('AI status', 'status')}
                  </th>
                )}
                <th className="menu-col">
                  <span className="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {display.map((item) => {
                const owner = members.find((person) => person.id === item.owner);
                const checked = ids.includes(item.id);
                const size = item.color
                  ? fileCount(active.filter((i) => i.parent === item.id).length)
                  : humanSize(item.size);
                const modified = timeAgo(time(item), prefs.timezone);
                return (
                  <FileContextMenu item={item} key={item.id}>
                    <tr className={cn(checked && 'checked-row')} onClick={() => openItem(item)}>
                      <td className="check-col" onClick={(e) => e.stopPropagation()}>
                        <Checkbox
                          aria-label={`Select ${item.name}`}
                          checked={checked}
                          onCheckedChange={() => select(item.id)}
                        />
                      </td>
                      <td>
                        <div className="flex min-w-0 items-center gap-2.5">
                          <button className="file-name" title={item.name}>
                            <FileIcon item={item} size={26} />
                            <span className="min-w-0">
                              <span className="block truncate">{item.name}</span>
                              <span className="mobile-file-meta">
                                {size} &middot; {modified}
                              </span>
                            </span>
                          </button>
                          {!bin && (
                            <button
                              className={cn('row-star', item.starred && 'is-starred')}
                              onClick={(e) => {
                                e.stopPropagation();
                                toggle(item, 'starred');
                              }}
                              aria-label={`${item.starred ? 'Unstar' : 'Star'} ${item.name}`}
                            >
                              <Star size={15} fill={item.starred ? 'currentColor' : 'none'} />
                            </button>
                          )}
                        </div>
                      </td>
                      <td className="owner-col">
                        {owner ? (
                          <div className="flex items-center gap-2">
                            <Portrait person={owner} className="size-6" />
                            <span className="truncate">{owner.id === 'me' ? 'Me' : owner.name}</span>
                          </div>
                        ) : (
                          'Former member'
                        )}
                      </td>
                      <td className="date-col" title={dateLabel(time(item), prefs.timezone, true)}>
                        {modified}
                      </td>
                      <td className="size-col">{size}</td>
                      {!bin && admin.ai && (
                        <td className="ai-col">
                          <IndexBadge item={item} />
                        </td>
                      )}
                      <td className="menu-col" onClick={(e) => e.stopPropagation()}>
                        <FileMenu item={item} />
                      </td>
                    </tr>
                  </FileContextMenu>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
