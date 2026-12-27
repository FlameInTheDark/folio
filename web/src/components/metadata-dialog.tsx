import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  AlertCircle,
  ChevronDown,
  Copy,
  Info,
  LoaderCircle,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { DialogClose, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { FileIcon } from './graphics';
import { HelpTip } from './help-tip';
import { MetadataOverview } from './metadata-overview';
import { CopyIconButton, joinParts, row, validRows, type RowInput } from './metadata-parts';
import {
  formatDateTime,
  formatDuration,
  formatTagValue,
  hasMetadataDocument,
  isWorkingStatus,
  kindLabels,
  sortedTagGroups,
  type FileMetadataData,
  type FileMetadataDocument,
} from '@/lib/file-metadata';
import { fileApiError, getFileMetadata, refreshFileMetadata } from '@/lib/file-api';
import { humanSize, timeZones, type Item } from '@/lib/files';
import { copyText } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';

function Callout({
  tone,
  children,
  icon,
}: {
  tone: 'brand' | 'amber' | 'red' | 'muted';
  children: ReactNode;
  icon?: ReactNode;
}) {
  const tones = {
    brand: 'border-brand-text/20 bg-brand-light/50 text-brand-text',
    amber: 'border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-200',
    red: 'border-destructive/30 bg-destructive/5 text-destructive',
    muted: 'border-border bg-muted/35 text-muted-foreground',
  };
  return (
    <div
      className={cn(
        'flex items-start gap-2 rounded-xl border px-3.5 py-2.5 text-[12px] leading-5',
        tones[tone],
      )}
    >
      <span className="mt-0.5 shrink-0">{icon ?? <Info size={14} />}</span>
      <div className="min-w-0 flex-1 break-words">{children}</div>
    </div>
  );
}

function indexStatusLabel(value?: string): string {
  switch (value) {
    case 'pending':
      return 'Pending';
    case 'processing':
      return 'Processing';
    case 'indexed':
      return 'Indexed';
    case 'skipped':
      return 'Not indexed';
    case 'failed':
      return 'Failed';
    default:
      return value ?? '';
  }
}

function SummaryCard({
  item,
  data,
  doc,
  timeZone,
}: {
  item: Item;
  data: FileMetadataData;
  doc: FileMetadataDocument | null;
  timeZone?: string;
}) {
  const rawBasic = data.basic;
  const kind = rawBasic?.kind ?? doc?.kind ?? 'other';
  const kindLabel = kindLabels[kind] ?? 'File';
  const sizeBytes = rawBasic?.size_bytes ?? item.size;
  const mimeValue = rawBasic?.mime_type ?? item.mime ?? '';
  const name = rawBasic?.name || item.name;
  const quickFacts: string[] = [];
  if (doc?.image?.width && doc.image.height) quickFacts.push(`${doc.image.width} × ${doc.image.height}`);
  if (doc?.image?.megapixels) quickFacts.push(`${doc.image.megapixels} MP`);
  if (doc?.video?.duration_seconds) quickFacts.push(formatDuration(doc.video.duration_seconds));
  if (doc?.audio?.duration_seconds) quickFacts.push(formatDuration(doc.audio.duration_seconds));
  if (doc?.pdf?.page_count) quickFacts.push(`${doc.pdf.page_count} page${doc.pdf.page_count === 1 ? '' : 's'}`);
  if (doc?.video?.streams?.[0]?.codec) quickFacts.push(doc.video.streams[0].codec.toUpperCase());
  if (doc?.audio?.codec) quickFacts.push(doc.audio.codec.toUpperCase());
  const formatLabel = doc?.common?.format ? joinParts([kindLabel, doc.common.format]) : kindLabel;
  const sizeValue = sizeBytes
    ? `${humanSize(sizeBytes)} (${sizeBytes.toLocaleString()} bytes)`
    : humanSize(0);
  const detected = doc?.common?.detected_mime;
  const basicRows: RowInput[] = [
    row('File type', formatLabel),
    row('Size', sizeValue),
    row('MIME type', mimeValue),
    row('Extension', rawBasic?.extension ? `.${rawBasic.extension}` : undefined),
    row(
      'Version',
      rawBasic?.version_number !== undefined ? `Version ${rawBasic.version_number}` : rawBasic?.version_id,
    ),
    row('Index status', indexStatusLabel(rawBasic?.index_status)),
    row('Modified', formatDateTime(rawBasic?.modified_at, timeZone)),
    row('Version created', formatDateTime(rawBasic?.version_created_at, timeZone)),
    row('SHA-256', rawBasic?.sha256, { wide: true, mono: true }),
  ];
  if (doc?.common?.mime_type_match === false) {
    basicRows.push(
      row(
        'Detected MIME',
        joinParts(
          [detected, doc.common.format ? `(${doc.common.format})` : undefined],
          ' ',
        ) || 'Different from declared MIME type',
        { wide: true },
      ),
    );
  }
  return (
    <>
      <section className="grid gap-4 rounded-xl border p-4">
        <div className="flex items-start gap-3">
          <div className="grid size-11 shrink-0 place-items-center rounded-lg bg-muted">
            <FileIcon item={item} size={30} />
          </div>
          <div className="min-w-0 flex-1">
            <div className="text-[15px] leading-6 font-semibold break-words">
              {name}
            </div>
            <div className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-muted-foreground">
              <span className="rounded-full border bg-muted/40 px-2 py-0.5 text-foreground">
                {kindLabel}
              </span>
              <span className="break-all">{mimeValue}</span>
              <span>·</span>
              <span>{humanSize(sizeBytes)}</span>
              {quickFacts.map((fact) => (
                <span key={fact} className="inline-flex items-center gap-1.5">
                  <span>·</span>
                  <span className="text-foreground">{fact}</span>
                </span>
              ))}
            </div>
          </div>
        </div>
        <dl className="grid min-w-0 gap-x-6 gap-y-2.5 border-t pt-3 sm:grid-cols-2">
          {validRows(basicRows).map((entry) => (
            <div
              key={entry.label}
              className={cn('grid min-w-0 gap-0.5', entry.wide && 'sm:col-span-2')}
            >
              <dt className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
                {entry.label}
              </dt>
              <dd
                className={cn(
                  'flex min-w-0 items-start gap-1 text-[13px] leading-5 text-foreground',
                  entry.mono && 'font-mono text-[12px]',
                )}
              >
                <span
                  className={cn(
                    'min-w-0 flex-1 break-words select-text',
                    entry.mono && 'break-all',
                  )}
                >
                  {String(entry.value)}
                </span>
                <CopyIconButton
                  value={entry.copy ?? String(entry.value)}
                  label={`Copy ${entry.label}`}
                />
              </dd>
            </div>
          ))}
        </dl>
      </section>
    </>
  );
}

function TagRow({ name, value }: { name: string; value: unknown }) {
  const [expanded, setExpanded] = useState(false);
  const text = formatTagValue(value);
  const long = text.length > 240 || text.split('\n').length > 4;
  const shown = long && !expanded ? `${text.slice(0, 240).trimEnd()}…` : text;
  return (
    <div className="grid min-w-0 gap-1 border-t px-3 py-2 first:border-t-0 sm:grid-cols-[minmax(0,220px)_minmax(0,1fr)] sm:gap-3">
      <div className="min-w-0 font-mono text-[12px] break-all text-muted-foreground">{name}</div>
      <div className="flex min-w-0 items-start gap-1.5">
        <pre className="min-w-0 flex-1 font-mono text-[12px] leading-5 break-words whitespace-pre-wrap text-foreground select-text">
          {shown}
        </pre>
        <div className="flex shrink-0 items-center gap-0.5">
          {long && (
            <button
              type="button"
              className="text-btn px-1 text-[11px]"
              onClick={() => setExpanded((current) => !current)}
            >
              {expanded ? 'Less' : 'More'}
            </button>
          )}
          <CopyIconButton value={text} label={`Copy ${name}`} />
        </div>
      </div>
    </div>
  );
}

function RawMetadata({ doc, status }: { doc: FileMetadataDocument | null; status?: string }) {
  const groups = useMemo(() => sortedTagGroups(doc?.tags), [doc?.tags]);
  const [query, setQuery] = useState('');
  const [closed, setClosed] = useState<Record<string, boolean>>({});
  const normalized = query.trim().toLowerCase();

  const filtered = useMemo(() => {
    return groups
      .map(([group, tags]) => {
        const entries = Object.entries(tags);
        if (!normalized) return { group, entries };
        if (group.toLowerCase().includes(normalized)) return { group, entries };
        const matched = entries.filter(
          ([key, value]) =>
            key.toLowerCase().includes(normalized) ||
            formatTagValue(value).toLowerCase().includes(normalized),
        );
        return { group, entries: matched };
      })
      .filter((entry) => entry.entries.length > 0);
  }, [groups, normalized]);

  const totalTags = groups.reduce((sum, [, tags]) => sum + Object.keys(tags).length, 0);
  const shownTags = filtered.reduce((sum, entry) => sum + entry.entries.length, 0);

  if (!doc || totalTags === 0) {
    return (
      <div className="grid place-items-center gap-2 rounded-xl border bg-muted/25 px-4 py-12 text-center">
        <Search size={24} className="text-muted-foreground/60" />
        <p className="text-[13px] text-muted-foreground">
          {isWorkingStatus(status)
            ? 'Raw metadata tags will appear once analysis finishes.'
            : 'No raw metadata tags were found for this file.'}
        </p>
      </div>
    );
  }

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[200px] flex-1">
          <Search
            size={15}
            className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search metadata tags and values"
            aria-label="Search metadata tags and values"
            className="h-9 pl-9 text-[13px]"
          />
        </div>
        <span className="text-[12px] whitespace-nowrap text-muted-foreground">
          {normalized ? `${shownTags} of ${totalTags} tags` : `${totalTags} tags · ${groups.length} groups`}
        </span>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void copyText(JSON.stringify(doc, null, 2), 'Metadata JSON copied')}
        >
          <Copy size={14} />
          Copy all JSON
        </Button>
      </div>
      {filtered.length === 0 ? (
        <div className="rounded-xl border bg-muted/25 px-4 py-10 text-center text-[13px] text-muted-foreground">
          No metadata tags match “{query.trim()}”.
        </div>
      ) : (
        <div className="grid gap-2.5">
          {filtered.map(({ group, entries }) => {
            const isClosed = !normalized && Boolean(closed[group]);
            return (
              <section key={group} className="overflow-hidden rounded-xl border">
                <div className="flex items-center gap-1 bg-muted/25 px-3 py-1.5">
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-2 py-1 text-left"
                    aria-expanded={!isClosed}
                    onClick={() =>
                      setClosed((current) => ({ ...current, [group]: !current[group] }))
                    }
                  >
                    <ChevronDown
                      size={15}
                      className={cn(
                        'shrink-0 text-muted-foreground transition-transform',
                        isClosed && '-rotate-90',
                      )}
                    />
                    <span className="min-w-0 truncate text-[13px] font-semibold">{group}</span>
                    <span className="shrink-0 rounded-full bg-background px-2 py-0.5 text-[11px] text-muted-foreground">
                      {entries.length}
                    </span>
                  </button>
                  <CopyIconButton
                    value={JSON.stringify(Object.fromEntries(entries), null, 2)}
                    label={`Copy ${group} tags`}
                  />
                </div>
                {!isClosed && (
                  <div className="bg-background">
                    {entries.map(([name, value]) => (
                      <TagRow key={name} name={name} value={value} />
                    ))}
                  </div>
                )}
              </section>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function MetadataDialog({ item }: { item: Item }) {
  const { prefs } = useWorkspace();
  const [data, setData] = useState<FileMetadataData | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [tab, setTab] = useState<'overview' | 'all'>('overview');
  const timeZone = prefs.timezone ? (timeZones[prefs.timezone] ?? prefs.timezone) : undefined;
  const requestRef = useRef(0);

  const load = useCallback(async () => {
    setError(null);
    try {
      const next = (await getFileMetadata(item.id)) as FileMetadataData;
      setData(next);
      return next;
    } catch (err) {
      setError(fileApiError(err, 'Could not load file metadata.'));
      return null;
    } finally {
      setLoading(false);
    }
  }, [item.id]);

  useEffect(() => {
    setLoading(true);
    setData(null);
    setError(null);
    setTab('overview');
    void load();
  }, [load]);

  const status = data?.status;
  useEffect(() => {
    if (!isWorkingStatus(status)) return;
    const requestId = ++requestRef.current;
    const interval = window.setInterval(() => {
      void getFileMetadata(item.id)
        .then((next) => {
          if (requestRef.current === requestId) setData(next as FileMetadataData);
        })
        .catch(() => undefined);
    }, 2000);
    return () => window.clearInterval(interval);
  }, [item.id, status]);

  const working = isWorkingStatus(status);
  const doc = hasMetadataDocument(data) ? data.metadata : null;
  const showTabs = Boolean(doc);
  const tagGroups = useMemo(() => sortedTagGroups(doc?.tags), [doc?.tags]);
  const tagCount = tagGroups.reduce((sum, [, tags]) => sum + Object.keys(tags).length, 0);

  async function refresh() {
    if (!data?.can_refresh || refreshing || working) return;
    setRefreshing(true);
    try {
      const next = (await refreshFileMetadata(item.id)) as FileMetadataData;
      setData(next);
      toast.success('Analyzing file metadata…');
    } catch (err) {
      toast.error(fileApiError(err, 'Could not refresh file metadata.'));
    } finally {
      setRefreshing(false);
    }
  }

  return (
    <DialogContent
      showCloseButton={false}
      aria-describedby={undefined}
      className="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(920px,94vw)]"
    >
      <div className="flex items-center gap-2.5 border-b px-4 py-3.5 sm:px-5">
        <FileIcon item={item} size={24} />
        <DialogTitle className="mr-auto min-w-0 truncate text-[16px]!">
          File info — {item.name}
        </DialogTitle>
        <button
          type="button"
          className={cn(
            'icon-btn disabled:opacity-60',
            (working || refreshing) && 'text-brand-text',
            !working &&
              !refreshing &&
              data &&
              (data.stale || data.status === 'failed' || data.status === 'none') &&
              'text-brand-text',
          )}
          disabled={!data?.can_refresh || refreshing || working}
          aria-label={
            refreshing
              ? 'Starting metadata refresh'
              : working
                ? doc
                  ? 'Refreshing metadata'
                  : 'Analyzing metadata'
                : 'Refresh metadata'
          }
          title={
            !data?.can_refresh && data
              ? 'You need edit access to refresh file metadata'
              : working
                ? 'Metadata analysis is running in the background'
                : 'Rescan the current file version'
          }
          onClick={() => void refresh()}
        >
          <RefreshCw size={17} className={cn((refreshing || working) && 'animate-spin')} />
        </button>
        <HelpTip label="File metadata" className="max-sm:hidden">
          Metadata is extracted in the background and is only available to people with access to
          this file. It is not exposed through public share links.
        </HelpTip>
        <DialogClose className="icon-btn" aria-label="Close file info">
          <X size={19} />
        </DialogClose>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="grid gap-4 p-4 sm:p-5">
          {loading ? (
            <div className="flex flex-col items-center gap-3 py-14 text-center text-[13px] text-muted-foreground">
              <LoaderCircle size={22} className="animate-spin text-brand-text" />
              Loading file information…
            </div>
          ) : error && !data ? (
            <div className="flex flex-col items-center gap-3 py-10 text-center">
              <AlertCircle size={24} className="text-destructive" />
              <p className="text-[13px] text-destructive">{error}</p>
              <Button type="button" variant="outline" size="sm" onClick={() => void load()}>
                Try again
              </Button>
            </div>
          ) : data ? (
            <>
              <SummaryCard item={item} data={data} doc={doc} timeZone={timeZone} />

              {doc?.common?.mime_type_match === false && (
                <Callout tone="amber">
                  The file content looks like{' '}
                  {doc.common.detected_mime || doc.common.format || 'a different format'} instead of{' '}
                  {data.basic?.mime_type || 'the declared format'}.
                </Callout>
              )}

              {data.stale && data.status === 'ready' && (
                <Callout tone="amber" icon={<AlertCircle size={14} />}>
                  This metadata belongs to an older version of the file. Refresh to analyze the
                  current version.
                </Callout>
              )}

              {working && doc && (
                <Callout
                  tone="brand"
                  icon={<LoaderCircle size={14} className="animate-spin" />}
                >
                  Refreshing metadata… Existing values remain visible until the new analysis finishes.
                </Callout>
              )}

              {data.status === 'failed' && (
                <Callout tone="red" icon={<AlertCircle size={14} />}>
                  <span className="font-medium">Metadata extraction failed.</span>{' '}
                  {data.error || 'The file could not be analyzed.'}
                  {data.can_refresh ? ' Use Refresh to try again.' : ''}
                </Callout>
              )}

              {data.status === 'unsupported' && (
                <Callout tone="muted">
                  Detailed metadata is not available for this file type. Basic file information and
                  any partial results are still shown.
                  {data.error ? ` ${data.error}.` : ''}
                </Callout>
              )}

              {data.status === 'none' && (
                <Callout tone="muted">
                  This file has not been analyzed yet.
                  {data.can_refresh ? ' Use Refresh to scan it.' : ''}
                </Callout>
              )}

              {doc?.notes && doc.notes.length > 0 && (
                <Callout tone="muted">
                  <span className="font-medium text-foreground">Analysis notes</span>
                  <ul className="mt-1 grid list-disc gap-0.5 pl-4">
                    {doc.notes.map((note) => (
                      <li key={note} className="break-words">
                        {note}
                      </li>
                    ))}
                  </ul>
                </Callout>
              )}

              {working && !doc && (
                <div className="grid gap-3 rounded-xl border p-4">
                  <div className="flex items-center gap-2 text-[13px] font-medium">
                    <LoaderCircle size={15} className="animate-spin text-brand-text" />
                    Reading file metadata…
                  </div>
                  <p className="text-[12px] text-muted-foreground">
                    Extracting technical details, tags and properties in the background. This panel
                    updates automatically.
                  </p>
                  <div className="grid gap-2" aria-hidden="true">
                    <div className="h-3 w-2/3 animate-pulse rounded bg-muted" />
                    <div className="h-3 w-1/2 animate-pulse rounded bg-muted" />
                    <div className="h-3 w-3/4 animate-pulse rounded bg-muted" />
                  </div>
                </div>
              )}

              {!working && data.status === 'none' && !doc && data.can_refresh && (
                <div className="flex justify-center rounded-xl border border-dashed p-6">
                  <Button type="button" variant="outline" onClick={() => void refresh()}>
                    <RefreshCw size={14} />
                    Analyze metadata
                  </Button>
                </div>
              )}

              {showTabs && doc && (
                <Tabs
                  value={tab}
                  onValueChange={(value) => setTab(value === 'all' ? 'all' : 'overview')}
                  className="min-w-0"
                >
                  <TabsList className="w-full max-w-sm">
                    <TabsTrigger value="overview">Overview</TabsTrigger>
                    <TabsTrigger value="all">
                      All metadata
                      {tagCount > 0 && (
                        <span className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] leading-none font-medium text-muted-foreground">
                          {tagCount}
                        </span>
                      )}
                    </TabsTrigger>
                  </TabsList>
                  <TabsContent value="overview" className="pt-1">
                    <MetadataOverview doc={doc} />
                  </TabsContent>
                  <TabsContent value="all" className="pt-1">
                    <RawMetadata doc={doc} status={data.status} />
                  </TabsContent>
                </Tabs>
              )}
            </>
          ) : null}
        </div>
      </div>
    </DialogContent>
  );
}
