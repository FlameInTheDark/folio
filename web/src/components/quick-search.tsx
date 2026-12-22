import { useEffect, useMemo, useState, type KeyboardEvent } from 'react';
import {
  ArrowDown,
  ArrowRight,
  ArrowUp,
  CornerDownLeft,
  MessageCircle,
  Search,
  SlidersHorizontal,
  Sparkles,
  X,
} from 'lucide-react';
import { DialogContent, DialogTitle } from './ui/dialog';
import { Button } from './ui/button';
import { Input } from './ui/input';
import { Label } from './ui/label';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Choice } from './common';
import { FileIcon } from './graphics';
import { FileContextMenu } from './file-menu';
import { cn } from '@/utils/cn';
import { useWorkspace } from '@/lib/workspace';
import {
  ancestors,
  category,
  DAY,
  extension,
  fileItemToItem,
  humanSize,
  MB,
  type Item,
} from '@/lib/files';
import { searchFiles } from '@/lib/file-api';

type SortField = 'relevance' | 'name' | 'size' | 'uploaded_at' | 'file_type' | 'extension';
type SortOrder = 'asc' | 'desc';

interface SearchFilterState {
  folderId: string;
  fileType: string;
  extension: string;
  minSize: string;
  maxSize: string;
  uploaded: string;
  sort: SortField;
  order: SortOrder;
}

interface RemoteSearch {
  key: string;
  items: Item[];
  total: number;
}

const defaultFilters: SearchFilterState = {
  folderId: '',
  fileType: '',
  extension: '',
  minSize: '',
  maxSize: '',
  uploaded: '',
  sort: 'relevance',
  order: 'desc',
};

const fileTypeOptions = [
  { value: 'all', label: 'All types' },
  { value: 'image', label: 'Image' },
  { value: 'pdf', label: 'PDF' },
  { value: 'document', label: 'Document' },
  { value: 'spreadsheet', label: 'Spreadsheet' },
  { value: 'presentation', label: 'Presentation' },
  { value: 'video', label: 'Video' },
  { value: 'audio', label: 'Audio' },
  { value: 'design', label: 'Design' },
  { value: 'archive', label: 'Archive' },
  { value: 'other', label: 'Other' },
];

const uploadedOptions = [
  { value: 'any', label: 'Any time' },
  { value: 'day', label: 'Past 24 hours' },
  { value: 'week', label: 'Past 7 days' },
  { value: 'month', label: 'Past 30 days' },
  { value: 'year', label: 'Past year' },
];

const sortOptions = [
  { value: 'relevance', label: 'Best match' },
  { value: 'name', label: 'Name' },
  { value: 'size', label: 'Size' },
  { value: 'uploaded_at', label: 'Uploaded date' },
  { value: 'file_type', label: 'File type' },
  { value: 'extension', label: 'Extension' },
];

const uploadedDays: Record<string, number> = { day: 1, week: 7, month: 30, year: 365 };
const fileTypeLabels = Object.fromEntries(fileTypeOptions.map((option) => [option.value, option.label]));
const uploadedLabels = Object.fromEntries(uploadedOptions.map((option) => [option.value, option.label]));
const sortLabels = Object.fromEntries(sortOptions.map((option) => [option.value, option.label]));

function normalizeExtension(value: string) {
  return value.trim().toLowerCase().replace(/^\.+/, '');
}

function compareItems(a: Item, b: Item, sort: SortField, order: SortOrder) {
  const byName = a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
  if (sort === 'relevance') return b.modified - a.modified || byName;
  const direction = order === 'asc' ? 1 : -1;
  let comparison = 0;
  switch (sort) {
    case 'name':
      comparison = byName;
      break;
    case 'size':
      comparison = a.size - b.size;
      break;
    case 'uploaded_at':
      comparison = a.modified - b.modified;
      break;
    case 'file_type':
      comparison = category(a).localeCompare(category(b));
      break;
    case 'extension':
      comparison = extension(a.name).localeCompare(extension(b.name));
      break;
  }
  if (comparison === 0) comparison = byName;
  return comparison * direction;
}

export function QuickSearch() {
  const { go, active, openItem, admin, recent, setItems } = useWorkspace();
  const [value, setValue] = useState('');
  const [cursor, setCursor] = useState(0);
  const [filters, setFilters] = useState<SearchFilterState>(defaultFilters);
  const [filterOpen, setFilterOpen] = useState(false);
  const [remote, setRemote] = useState<RemoteSearch | null>(null);
  const [searching, setSearching] = useState(false);

  const query = value.trim();
  const queryLower = query.toLowerCase();
  const extensionFilter = normalizeExtension(filters.extension);
  const activeFilterCount = [
    filters.folderId,
    filters.fileType,
    extensionFilter,
    filters.minSize.trim() || filters.maxSize.trim(),
    filters.uploaded,
  ].filter(Boolean).length;
  const hasFilters = activeFilterCount > 0;
  const sortChanged = filters.sort !== defaultFilters.sort || filters.order !== defaultFilters.order;
  const searchMode = Boolean(query || hasFilters || sortChanged);
  const searchKey = JSON.stringify([
    query,
    filters.folderId,
    filters.fileType,
    extensionFilter,
    filters.minSize.trim(),
    filters.maxSize.trim(),
    filters.uploaded,
    filters.sort,
    filters.order,
  ]);

  const minValue = filters.minSize.trim() === '' ? undefined : Number(filters.minSize);
  const maxValue = filters.maxSize.trim() === '' ? undefined : Number(filters.maxSize);
  const minInvalid = minValue !== undefined && (!Number.isFinite(minValue) || minValue < 0);
  const maxInvalid = maxValue !== undefined && (!Number.isFinite(maxValue) || maxValue < 0);
  const sizeError = minInvalid || maxInvalid
    ? 'Enter a valid size in MB.'
    : minValue !== undefined && maxValue !== undefined && minValue > maxValue
      ? 'Minimum size must not exceed maximum size.'
      : null;
  const minBytes = !sizeError && minValue !== undefined ? Math.round(minValue * MB) : undefined;
  const maxBytes = !sizeError && maxValue !== undefined ? Math.round(maxValue * MB) : undefined;

  const uploadedAfter = useMemo(() => {
    const days = uploadedDays[filters.uploaded];
    return days ? new Date(Date.now() - days * DAY).toISOString() : undefined;
  }, [filters.uploaded]);

  const folderOptions = useMemo(() => {
    const folders = active
      .filter((item) => item.color)
      .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }));
    return [
      { value: 'all', label: 'All files' },
      ...folders.map((folder) => ({
        value: folder.id,
        label:
          [...ancestors(folder, active).map((parent) => parent.name), folder.name].join(' / ') || folder.name,
      })),
    ];
  }, [active]);

  function updateFilter<K extends keyof SearchFilterState>(key: K, next: SearchFilterState[K]) {
    setFilters((prev) => ({ ...prev, [key]: next }));
    setCursor(0);
  }

  function resetFilters() {
    setFilters(defaultFilters);
    setCursor(0);
  }

  const localResults = useMemo(() => {
    if (sizeError) return [];
    if (!queryLower && !hasFilters && !sortChanged) return recent.slice(0, 5);
    const words = queryLower ? queryLower.split(/\s+/).filter(Boolean) : [];
    const uploadedTime = uploadedAfter ? Date.parse(uploadedAfter) : undefined;
    return active
      .filter((item) => {
        if (item.color) return false;
        if (words.length && !words.every((word) => item.name.toLowerCase().includes(word))) return false;
        if (filters.fileType && category(item).toLowerCase() !== filters.fileType) return false;
        if (extensionFilter && extension(item.name) !== extensionFilter) return false;
        if (minBytes !== undefined && item.size < minBytes) return false;
        if (maxBytes !== undefined && item.size > maxBytes) return false;
        if (uploadedTime !== undefined && item.modified < uploadedTime) return false;
        if (filters.folderId) {
          if (
            item.parent !== filters.folderId &&
            !ancestors(item, active).some((parent) => parent.id === filters.folderId)
          ) {
            return false;
          }
        }
        return true;
      })
      .sort((a, b) => compareItems(a, b, filters.sort, filters.order));
  }, [
    active,
    extensionFilter,
    filters.fileType,
    filters.folderId,
    filters.order,
    filters.sort,
    hasFilters,
    maxBytes,
    minBytes,
    queryLower,
    recent,
    sizeError,
    sortChanged,
    uploadedAfter,
  ]);

  useEffect(() => {
    if (!searchMode || sizeError) {
      setRemote(null);
      setSearching(false);
      return;
    }
    let cancelled = false;
    const key = searchKey;
    setSearching(true);
    const timer = window.setTimeout(() => {
      searchFiles({
        q: query || undefined,
        folderId: filters.folderId || undefined,
        fileType: filters.fileType || undefined,
        extension: extensionFilter || undefined,
        minSize: minBytes,
        maxSize: maxBytes,
        uploadedAfter,
        sort: filters.sort,
        order: filters.order,
        limit: 20,
      })
        .then((response) => {
          if (cancelled) return;
          const mapped = (response.items ?? [])
            .filter((item) => Boolean(item.id))
            .map((item) =>
              fileItemToItem(
                {
                  id: item.id,
                  name: item.name,
                  size_bytes: item.size_bytes,
                  mime_type: item.mime_type,
                  index_status: item.index_status,
                  modified_at: item.uploaded_at,
                },
                '',
              ),
            );
          setRemote({ key, items: mapped, total: response.total ?? mapped.length });
        })
        .catch(() => {
          if (!cancelled) setRemote(null);
        })
        .finally(() => {
          if (!cancelled) setSearching(false);
        });
    }, 200);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [
    extensionFilter,
    filters.fileType,
    filters.folderId,
    filters.order,
    filters.sort,
    maxBytes,
    minBytes,
    query,
    searchKey,
    searchMode,
    sizeError,
    uploadedAfter,
  ]);

  const remoteResult = searchMode && remote?.key === searchKey ? remote : null;
  const results = remoteResult ? remoteResult.items : localResults;
  const resultTotal = remoteResult?.total ?? null;

  const chips = useMemo(() => {
    const items: { key: string; label: string; remove: () => void }[] = [];
    if (filters.folderId) {
      const folder = active.find((item) => item.id === filters.folderId);
      items.push({
        key: 'folderId',
        label: `In ${folder?.name ?? 'folder'}`,
        remove: () => updateFilter('folderId', ''),
      });
    }
    if (filters.fileType) {
      items.push({
        key: 'fileType',
        label: fileTypeLabels[filters.fileType] ?? filters.fileType,
        remove: () => updateFilter('fileType', ''),
      });
    }
    if (extensionFilter) {
      items.push({
        key: 'extension',
        label: `.${extensionFilter}`,
        remove: () => updateFilter('extension', ''),
      });
    }
    if (filters.minSize.trim() || filters.maxSize.trim()) {
      const min = filters.minSize.trim();
      const max = filters.maxSize.trim();
      items.push({
        key: 'size',
        label: min && max ? `${min}–${max} MB` : min ? `≥ ${min} MB` : `≤ ${max} MB`,
        remove: () =>
          setFilters((prev) => ({
            ...prev,
            minSize: '',
            maxSize: '',
          })),
      });
    }
    if (filters.uploaded) {
      items.push({
        key: 'uploaded',
        label: uploadedLabels[filters.uploaded] ?? filters.uploaded,
        remove: () => updateFilter('uploaded', ''),
      });
    }
    return items;
  }, [active, extensionFilter, filters.fileType, filters.folderId, filters.maxSize, filters.minSize, filters.uploaded]);

  const actions = admin.ai ? ['files', 'chat'] : [];
  const count = results.length + actions.length;
  const orderDisabled = filters.sort === 'relevance';

  function choose(index: number) {
    if (results[index]) {
      const result = results[index];
      const existing = active.find((entry) => entry.id === result.id);
      const item = existing ?? result;
      if (!existing) setItems((prev) => (prev.some((entry) => entry.id === item.id) ? prev : [item, ...prev]));
      openItem(item);
    } else if (actions[index - results.length])
      go('ai', actions[index - results.length], query ? { q: query } : undefined);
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
      className="top-[min(15dvh,140px)] flex max-h-[79dvh]! translate-y-0 flex-col gap-0 overflow-hidden! p-0 sm:max-w-[590px]"
      aria-describedby={undefined}
    >
      <DialogTitle className="sr-only">Search files</DialogTitle>
      <div className="flex shrink-0 items-center gap-3 border-b px-5">
        <Search size={20} className="text-muted-foreground" />
        <input
          className="h-[64px] min-w-0 flex-1 pr-8 text-base outline-none"
          value={value}
          onChange={(e) => {
            setValue(e.target.value);
            setCursor(0);
          }}
          onKeyDown={key}
          autoFocus
          aria-label="Search files"
          placeholder="Search files..."
        />
      </div>
      <div className="flex min-h-[49px] shrink-0 items-center gap-2 border-b px-4 py-2">
        <Popover open={filterOpen} onOpenChange={setFilterOpen}>
          <PopoverTrigger asChild>
            <Button
              variant="outline"
              size="sm"
              className={cn(
                'h-8 shrink-0 gap-1.5 rounded-lg px-2.5 text-[13px] shadow-none',
                activeFilterCount > 0 && 'border-primary/40 bg-brand-light text-brand-text hover:bg-brand-light',
              )}
            >
              <SlidersHorizontal size={15} />
              Filters
              {activeFilterCount > 0 && (
                <span className="grid min-w-4 place-items-center rounded-full bg-primary px-1 text-[10px] leading-4 text-primary-foreground">
                  {activeFilterCount}
                </span>
              )}
            </Button>
          </PopoverTrigger>
          <PopoverContent
            align="start"
            sideOffset={8}
            collisionPadding={12}
            className="max-h-[var(--radix-popover-content-available-height)] w-[min(340px,calc(100vw-24px))] overflow-auto"
          >
            <div className="mb-4 flex items-center justify-between">
              <h3>Filters</h3>
              <button type="button" className="text-btn text-[13px]" onClick={resetFilters}>
                Reset all
              </button>
            </div>
            <div className="grid gap-4">
              <div className="grid grid-cols-2 gap-3">
                <div className="field">
                  <Label className="text-[13px]">File type</Label>
                  <Choice
                    label="File type"
                    value={filters.fileType || 'all'}
                    options={fileTypeOptions}
                    onValueChange={(next) => updateFilter('fileType', next === 'all' ? '' : next)}
                  />
                </div>
                <div className="field">
                  <Label htmlFor="search-extension" className="text-[13px]">
                    Extension
                  </Label>
                  <Input
                    id="search-extension"
                    placeholder="e.g. jpg"
                    className="h-9!"
                    autoComplete="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    value={filters.extension}
                    onChange={(event) => updateFilter('extension', event.target.value)}
                  />
                </div>
              </div>
              <div className="field">
                <Label className="text-[13px]">Location</Label>
                <Choice
                  label="Location"
                  value={filters.folderId || 'all'}
                  options={folderOptions}
                  onValueChange={(next) => updateFilter('folderId', next === 'all' ? '' : next)}
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div className="field">
                  <Label htmlFor="search-min-size" className="text-[13px]">
                    Min size (MB)
                  </Label>
                  <Input
                    id="search-min-size"
                    type="number"
                    min="0"
                    step="any"
                    inputMode="decimal"
                    placeholder="Any"
                    className="h-9!"
                    value={filters.minSize}
                    aria-invalid={minInvalid || undefined}
                    onChange={(event) => updateFilter('minSize', event.target.value)}
                  />
                </div>
                <div className="field">
                  <Label htmlFor="search-max-size" className="text-[13px]">
                    Max size (MB)
                  </Label>
                  <Input
                    id="search-max-size"
                    type="number"
                    min="0"
                    step="any"
                    inputMode="decimal"
                    placeholder="Any"
                    className="h-9!"
                    value={filters.maxSize}
                    aria-invalid={maxInvalid || undefined}
                    onChange={(event) => updateFilter('maxSize', event.target.value)}
                  />
                </div>
              </div>
              {sizeError && (
                <p className="-mt-2 text-xs text-destructive" role="alert">
                  {sizeError}
                </p>
              )}
              <div className="field">
                <Label className="text-[13px]">Uploaded</Label>
                <Choice
                  label="Uploaded"
                  value={filters.uploaded || 'any'}
                  options={uploadedOptions}
                  onValueChange={(next) => updateFilter('uploaded', next === 'any' ? '' : next)}
                />
              </div>
              <div className="grid grid-cols-[minmax(0,1fr)_auto] items-end gap-2 border-t pt-4">
                <div className="field">
                  <Label className="text-[13px]">Sort by</Label>
                  <Choice
                    label="Sort by"
                    value={filters.sort}
                    options={sortOptions}
                    onValueChange={(next) => updateFilter('sort', next as SortField)}
                  />
                </div>
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  disabled={orderDisabled}
                  aria-label={filters.order === 'asc' ? 'Sort descending' : 'Sort ascending'}
                  title={
                    orderDisabled
                      ? 'Best match is ranked by relevance'
                      : filters.order === 'asc'
                        ? 'Ascending'
                        : 'Descending'
                  }
                  onClick={() => updateFilter('order', filters.order === 'asc' ? 'desc' : 'asc')}
                >
                  {filters.order === 'asc' ? <ArrowUp size={16} /> : <ArrowDown size={16} />}
                </Button>
              </div>
              <Button
                type="button"
                className="w-full"
                disabled={Boolean(sizeError)}
                onClick={() => setFilterOpen(false)}
              >
                {searching
                  ? 'Searching...'
                  : resultTotal !== null
                    ? `Show ${resultTotal} result${resultTotal === 1 ? '' : 's'}`
                    : 'Show results'}
              </Button>
            </div>
          </PopoverContent>
        </Popover>
        {chips.length > 0 ? (
          <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto scrollbar-hidden">
            {chips.map((chip) => (
              <button
                key={chip.key}
                type="button"
                onClick={chip.remove}
                className="inline-flex h-7 shrink-0 items-center gap-1.5 rounded-full border border-primary/20 bg-brand-light/70 px-2.5 text-xs font-medium text-brand-text transition-colors hover:bg-brand-light"
                aria-label={`Remove ${chip.label} filter`}
              >
                {chip.label}
                <X size={12} />
              </button>
            ))}
            {chips.length > 1 && (
              <button type="button" className="text-btn shrink-0 text-xs" onClick={resetFilters}>
                Clear all
              </button>
            )}
          </div>
        ) : (
          <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
            {sortChanged ? sortLabels[filters.sort] : 'All files'}
          </span>
        )}
        <button
          type="button"
          className="text-btn shrink-0 text-xs disabled:pointer-events-none disabled:opacity-70"
          disabled={orderDisabled}
          title={orderDisabled ? 'Best match is ranked by relevance' : 'Toggle sort order'}
          aria-label={filters.order === 'asc' ? 'Sort descending' : 'Sort ascending'}
          onClick={() => updateFilter('order', filters.order === 'asc' ? 'desc' : 'asc')}
        >
          <span className="max-[430px]:hidden">{sortLabels[filters.sort]}</span>
          {!orderDisabled && (filters.order === 'asc' ? <ArrowUp size={13} /> : <ArrowDown size={13} />)}
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-2">
        <div className="flex items-center justify-between px-3 py-2 text-xs font-medium text-muted-foreground">
          <span>
            {!searchMode ? 'Recently opened' : searching ? 'Searching...' : 'Matching files'}
          </span>
          {searchMode && !searching && resultTotal !== null && (
            <span>
              {resultTotal} result{resultTotal === 1 ? '' : 's'}
            </span>
          )}
        </div>
        {results.map((item, i) => {
          const known = active.find((entry) => entry.id === item.id);
          const path = ancestors(known ?? item, active)
            .map((parent) => parent.name)
            .join(' / ');
          return (
            <FileContextMenu item={known ?? item} key={item.id}>
              <button {...itemProps(i)}>
                <FileIcon item={known ?? item} size={23} />
                <span className="min-w-0 flex-1 truncate font-[520]">{item.name}</span>
                <span className="max-w-[32%] truncate text-xs text-muted-foreground">
                  {path ||
                    (item.color ? 'Folder' : `${category(item)} · ${humanSize(item.size)}`)}
                </span>
                {cursor === i && <CornerDownLeft size={14} className="text-muted-foreground" />}
              </button>
            </FileContextMenu>
          );
        })}
        {!results.length && (
          <p className="px-3 py-4 text-sm text-muted-foreground">
            {searchMode
              ? searching
                ? 'Searching indexed files...'
                : sizeError || 'No files match your search.'
              : 'No recently opened files.'}
          </p>
        )}
      </div>
      {admin.ai && (
        <div className="shrink-0 border-t p-2">
          {actions.map((mode, i) => (
            <button key={mode} {...itemProps(i + results.length)}>
              {mode === 'files' ? (
                <Sparkles size={18} className="text-primary" />
              ) : (
                <MessageCircle size={18} className="text-primary" />
              )}
              <span className="min-w-0 flex-1 truncate">
                {mode === 'files' ? 'Search file contents with AI' : 'Ask AI about your files'}
                {query && `: ${query}`}
              </span>
              <ArrowRight size={16} className="text-muted-foreground" />
            </button>
          ))}
        </div>
      )}
    </DialogContent>
  );
}
