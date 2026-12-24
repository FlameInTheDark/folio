import { useCallback, useEffect, useRef, useState } from 'react';
import { get } from 'idb-keyval';
import {
  ArrowUpRight,
  Download,
  FileText,
  FolderOpen,
  Maximize2,
  Minus,
  Minimize2,
  Plus,
  RotateCcw,
  Scan,
  Share2,
  Sparkles,
  Star,
  Trash2,
  X,
} from 'lucide-react';
import {
  TransformComponent,
  TransformWrapper,
  type ReactZoomPanPinchContentRef,
  type ReactZoomPanPinchRef,
} from 'react-zoom-pan-pinch';
import { DialogClose, DialogContent, DialogTitle } from './ui/dialog';
import { Button } from './ui/button';
import { FileIcon, Portrait } from './graphics';
import { DocumentArt, hasDocumentArt } from './document-art';
import { Markdown } from './markdown';
import { IndexBadge } from './file-cards';
import { FileMenu } from './file-menu';
import { downloadFile } from '@/lib/file-api';
import {
  category,
  dateLabel,
  extension,
  fileCount,
  humanSize,
  indexStatus,
  nestedItems,
  totalBytes,
  type Item,
} from '@/lib/files';
import { usePreviewUrl } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';

const IMAGE_MAX_ZOOM_FACTOR = 8;
const IMAGE_VIEW_PADDING = 20;

function calculateImageFit(viewport: HTMLDivElement, image: HTMLImageElement) {
  const naturalWidth = image.naturalWidth || image.width;
  const naturalHeight = image.naturalHeight || image.height;
  if (!naturalWidth || !naturalHeight || !viewport.clientWidth || !viewport.clientHeight) return 1;
  const maxWidth = Math.max(1, viewport.clientWidth - IMAGE_VIEW_PADDING * 2);
  const maxHeight = Math.max(1, viewport.clientHeight - IMAGE_VIEW_PADDING * 2);
  return Math.min(1, maxWidth / naturalWidth, maxHeight / naturalHeight);
}

function ImagePreview({ item, url, onError }: { item: Item; url: string; onError: () => void }) {
  const viewportRef = useRef<HTMLDivElement>(null);
  const imageRef = useRef<HTMLImageElement>(null);
  const controlsRef = useRef<ReactZoomPanPinchContentRef>(null);
  const fitScaleRef = useRef(1);
  const scaleRef = useRef(1);
  const [fitScale, setFitScale] = useState(1);
  const [scale, setScale] = useState(1);
  const [loaded, setLoaded] = useState(false);
  const [panning, setPanning] = useState(false);

  const maxScale = Math.max(1, fitScale * IMAGE_MAX_ZOOM_FACTOR);

  const applyFit = useCallback((animated = false) => {
    const viewport = viewportRef.current;
    const image = imageRef.current;
    if (!viewport || !image) return;
    const next = calculateImageFit(viewport, image);
    fitScaleRef.current = next;
    scaleRef.current = next;
    setFitScale(next);
    setScale(next);
    controlsRef.current?.centerView(next, animated ? 180 : 0);
  }, []);

  const handleImageLoad = useCallback(() => {
    requestAnimationFrame(() => {
      applyFit(false);
      setLoaded(true);
    });
  }, [applyFit]);

  useEffect(() => {
    setLoaded(false);
    setPanning(false);
    fitScaleRef.current = 1;
    scaleRef.current = 1;
    setFitScale(1);
    setScale(1);
  }, [url]);

  useEffect(() => {
    if (!loaded) return;
    const viewport = viewportRef.current;
    if (!viewport) return;

    const observer = new ResizeObserver(() => {
      const image = imageRef.current;
      if (!image) return;
      const next = calculateImageFit(viewport, image);
      if (Math.abs(next - fitScaleRef.current) < 0.0005) return;
      applyFit(false);
    });
    observer.observe(viewport);
    return () => observer.disconnect();
  }, [applyFit, loaded]);

  useEffect(() => {
    if (!loaded) return;
    const viewport = viewportRef.current;
    if (!viewport) return;

    const handleWheel = (event: WheelEvent) => {
      const controls = controlsRef.current;
      if (!controls || event.deltaY === 0) return;
      event.preventDefault();
      event.stopPropagation();
      const unit =
        event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? viewport.clientHeight || 800 : 1;
      const delta = event.deltaY * unit;
      const current = scaleRef.current;
      const min = fitScaleRef.current;
      const max = Math.max(1, min * IMAGE_MAX_ZOOM_FACTOR);
      const next = Math.min(max, Math.max(min, current * Math.exp(-delta * 0.0015)));
      if (Math.abs(next - current) < 0.0001) return;
      void controls.zoomToPoint(next, event.clientX, event.clientY, 0);
    };

    viewport.addEventListener('wheel', handleWheel, { passive: false });
    return () => viewport.removeEventListener('wheel', handleWheel);
  }, [loaded]);

  const handleTransform = useCallback((_ref: ReactZoomPanPinchRef, state: { scale: number }) => {
    scaleRef.current = state.scale;
    setScale((current) => (Math.abs(current - state.scale) < 0.0005 ? current : state.scale));
  }, []);

  function zoomBy(direction: 1 | -1) {
    const controls = controlsRef.current;
    if (!controls) return;
    const step = Math.max(0.05, scaleRef.current * 0.25);
    if (direction > 0) void controls.zoomIn(step, 180);
    else void controls.zoomOut(step, 180);
  }

  const atFit = scale <= fitScale * 1.005;
  const atMax = scale >= maxScale * 0.999;
  const zoomPercent = Math.round((scale / Math.max(fitScale, 0.0001)) * 100);

  return (
    <div className="relative flex h-full min-h-0 w-full min-w-0 flex-1 self-stretch overflow-hidden bg-muted">
      <div ref={viewportRef} className="relative h-full w-full overflow-hidden">
        <TransformWrapper
          ref={controlsRef}
          initialScale={fitScale}
          minScale={fitScale}
          maxScale={maxScale}
          centerOnInit
          centerZoomedOut
          limitToBounds
          smooth
          wheel={{ disabled: true }}
          doubleClick={{
            mode: 'toggle',
            step: Math.max(0.3, fitScale * 1.5),
            animationTime: 200,
          }}
          zoomAnimation={{ size: 0, animationTime: 180 }}
          keyboard={{ panStep: 60, zoomStep: Math.max(0.15, fitScale * 0.4) }}
          onTransform={handleTransform}
          onPanningStart={() => setPanning(true)}
          onPanningStop={() => setPanning(false)}
        >
          <TransformComponent
            wrapperClass={cn(
              'touch-none select-none focus-visible:ring-2 focus-visible:ring-primary/40 focus-visible:ring-inset',
              !loaded
                ? 'cursor-default'
                : scale > fitScale + 0.001
                  ? panning
                    ? 'cursor-grabbing'
                    : 'cursor-grab'
                  : 'cursor-zoom-in',
            )}
            wrapperStyle={{ width: '100%', height: '100%' }}
            wrapperProps={{
              role: 'region',
              'aria-label':
                'Image viewer. Scroll or pinch to zoom, drag to pan, and double-click to toggle zoom.',
            }}
          >
            <img
              ref={imageRef}
              className={cn(
                'block max-w-none select-none transition-opacity duration-150',
                loaded ? 'opacity-100' : 'opacity-0',
              )}
              src={url}
              alt={item.name}
              draggable={false}
              onLoad={handleImageLoad}
              onError={onError}
            />
          </TransformComponent>
        </TransformWrapper>
      </div>
      {!loaded && (
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center text-xs text-muted-foreground">
          Loading image...
        </span>
      )}
      {loaded && (
        <div className="absolute top-3 right-3 z-10 flex items-center gap-0.5 rounded-lg border bg-background/90 p-1 shadow-sm backdrop-blur">
          <button
            type="button"
            className="icon-btn size-7 disabled:pointer-events-none disabled:opacity-35"
            aria-label="Zoom out"
            title="Zoom out"
            disabled={atFit}
            onClick={() => zoomBy(-1)}
          >
            <Minus size={15} />
          </button>
          <button
            type="button"
            className="h-7 min-w-[3.25rem] rounded-sm px-1.5 text-xs font-medium text-muted-foreground tabular-nums transition-colors hover:bg-accent hover:text-foreground"
            aria-label="Fit image to view"
            title="Fit to view"
            onClick={() => applyFit(true)}
          >
            {zoomPercent}%
          </button>
          <button
            type="button"
            className="icon-btn size-7 disabled:pointer-events-none disabled:opacity-35"
            aria-label="Zoom in"
            title="Zoom in"
            disabled={atMax}
            onClick={() => zoomBy(1)}
          >
            <Plus size={15} />
          </button>
          <button
            type="button"
            className="icon-btn size-7 disabled:pointer-events-none disabled:opacity-35"
            aria-label="Fit to view"
            title="Fit to view"
            disabled={atFit}
            onClick={() => applyFit(true)}
          >
            <Scan size={15} />
          </button>
        </div>
      )}
    </div>
  );
}

const textExtensions = new Set([
  'txt',
  'md',
  'markdown',
  'json',
  'log',
  'csv',
  'tsv',
  'yaml',
  'yml',
  'xml',
  'html',
  'htm',
  'css',
  'js',
  'jsx',
  'ts',
  'tsx',
  'go',
  'rs',
  'py',
  'java',
  'kt',
  'swift',
  'c',
  'h',
  'cpp',
  'hpp',
  'cs',
  'rb',
  'php',
  'sh',
  'sql',
  'toml',
  'ini',
  'conf',
  'env',
]);

function isTextPreviewable(item: Item) {
  const mime = (item.mime ?? '').toLowerCase();
  return (
    textExtensions.has(extension(item.name)) ||
    mime.startsWith('text/') ||
    mime === 'application/json' ||
    mime.endsWith('+json') ||
    mime === 'application/xml' ||
    mime.endsWith('+xml')
  );
}

function isMarkdownFile(item: Item) {
  const ext = extension(item.name);
  return ext === 'md' || ext === 'markdown' || (item.mime ?? '').toLowerCase().includes('markdown');
}

function TextPreview({ item }: { item: Item }) {
  const [content, setContent] = useState(item.text ?? '');
  const [loading, setLoading] = useState(!item.text && (item.remote || item.uploaded));
  const [error, setError] = useState('');
  const [truncated, setTruncated] = useState(false);

  useEffect(() => {
    if (item.text) {
      setContent(item.text);
      setLoading(false);
      setError('');
      setTruncated(false);
      return;
    }
    let cancelled = false;
    const load = async () => {
      setLoading(true);
      setError('');
      setTruncated(false);
      try {
        let blob: Blob;
        if (item.uploaded) {
          const stored = await get<Blob>(item.id);
          if (!stored) throw new Error('This local preview is unavailable.');
          blob = stored;
        } else if (item.remote) {
          const response = await downloadFile(item.id, true);
          if (!response.url) throw new Error('This preview is unavailable.');
          const fetched = await fetch(response.url);
          if (!fetched.ok) throw new Error('This preview is unavailable.');
          blob = await fetched.blob();
        } else {
          throw new Error('This preview is unavailable.');
        }
        const text = await blob.text();
        const limit = 500_000;
        if (!cancelled) {
          setContent(text.slice(0, limit));
          setTruncated(text.length > limit);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'This preview is unavailable.');
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [item.id, item.name, item.remote, item.uploaded, item.text]);

  return (
    <div className="h-full w-full overflow-auto p-4 sm:p-9">
      <div className="mx-auto min-h-full max-w-[820px] bg-background px-[7%] py-10 shadow-sm sm:py-14">
        {isMarkdownFile(item) && !loading && !error ? (
          <div className="preview-markdown">
            <Markdown text={content} />
          </div>
        ) : (
          <>
            <h2 className="line-clamp-any mb-7 text-[23px] leading-tight">{item.name.replace(/\.[^.]+$/, '')}</h2>
            {loading ? (
              <p className="text-[15px] text-muted-foreground">Loading preview...</p>
            ) : error ? (
              <p className="text-[15px] text-muted-foreground">{error}</p>
            ) : (
              <pre className="preview-text">{content}</pre>
            )}
          </>
        )}
        {truncated && (
          <p className="mt-5 text-xs text-muted-foreground">Preview truncated to the first 500,000 characters.</p>
        )}
      </div>
    </div>
  );
}

function Content({ item, startAt }: { item: Item; startAt?: number }) {
  const url = usePreviewUrl(item, true);
  const type = category(item);
  const [unavailable, setUnavailable] = useState(false);
  if ((item.uploaded || item.remote) && type === 'PDF' && url) {
    return <iframe title={item.name} className="h-full min-h-80 w-full" src={url} />;
  }
  if (!unavailable && type === 'Video' && url)
    return (
      <video
        key={`${url}:${startAt ?? 0}`}
        poster={item.cover}
        src={url}
        controls
        playsInline
        autoPlay
        muted
        onLoadedMetadata={(event) => {
          if (startAt === undefined || startAt <= 0) return;
          const video = event.currentTarget;
          const target = Number.isFinite(video.duration)
            ? Math.min(startAt, Math.max(0, video.duration - 0.1))
            : startAt;
          video.currentTime = Math.max(0, target);
        }}
        onError={() => setUnavailable(true)}
        className="max-h-full w-full"
      />
    );
  if (!unavailable && type === 'Audio' && url)
    return <audio src={url} controls onError={() => setUnavailable(true)} className="max-w-full" />;
  if (!unavailable && url && (type === 'Image' || item.cover))
    return <ImagePreview item={item} url={url} onError={() => setUnavailable(true)} />;
  if (hasDocumentArt(item))
    return item.rows ? (
      <div className="size-full overflow-auto sm:p-6">
        <div className="min-h-full min-w-[440px] bg-white shadow-xs">
          <DocumentArt item={item} />
        </div>
      </div>
    ) : (
      <DocumentArt item={item} />
    );
  if (!item.color && (isTextPreviewable(item) || item.text)) return <TextPreview item={item} />;
  return (
    <div className="grid justify-items-center gap-4 p-6 text-center text-muted-foreground">
      <FileIcon item={item} size={84} />
      {!item.color && <span>Download this file to see its contents.</span>}
    </div>
  );
}

export function FilePreview({ item, startAt }: { item: Item; startAt?: number }) {
  const { active, members, items, downloadItems, go, toggle, admin, setModal, restore, prefs, editor, route } = useWorkspace();
  const [fullscreen, setFullscreen] = useState(false);
  const owner = members.find((person) => person.id === item.owner);
  const owned = item.owner === 'me';
  const parent = items.find((i) => i.id === item.parent);
  const children = item.color ? nestedItems([item.id], item.trash ? items : active).filter((i) => !i.color) : [];
  const details = [
    ['Type', category(item)],
    ['Size', humanSize(item.color ? totalBytes(children) : item.size)],
    ['Modified', dateLabel(item.modified, prefs.timezone, true)],
  ];
  if (item.color) details.push(['Contents', fileCount(children.length)]);
  if (!item.color && item.indexedAt) {
    details.push(['Last ingested', dateLabel(item.indexedAt, prefs.timezone, true)]);
  }
  const isOffice = Boolean(
    !item.color && !item.trash && editor.enabled && editor.extensions?.includes(extension(item.name)),
  );
  const canEdit = owned || item.shareRole === 'editor';
  return (
    <DialogContent
      aria-describedby={undefined}
      showCloseButton={false}
      className={cn(
        'flex flex-col gap-0 overflow-hidden p-0',
        fullscreen
          ? 'inset-0! top-0! left-0! h-dvh! max-h-none! w-screen! max-w-none! translate-x-0! translate-y-0! rounded-none! border-0!'
          : 'max-h-[92dvh] sm:max-w-[min(1100px,94vw)]',
      )}
    >
      <div className="flex items-center gap-2.5 border-b px-4 py-3.5 sm:px-5">
        <FileIcon item={item} size={26} />
        <DialogTitle className="mr-auto min-w-0 truncate text-[16px]!">{item.name}</DialogTitle>
        {!item.trash && (
          <>
            <button
              className={cn('icon-btn', item.starred && 'text-amber-500')}
              aria-label={item.starred ? 'Remove from Starred' : 'Add to Starred'}
              onClick={() => toggle(item, 'starred')}
            >
              <Star size={17} fill={item.starred ? 'currentColor' : 'none'} />
            </button>
            {owned && (
              <button
                className="icon-btn max-sm:hidden"
                aria-label="Share"
                onClick={() => setModal({ kind: 'share', id: item.id })}
              >
                <Share2 size={17} />
              </button>
            )}
            <button className="icon-btn max-sm:hidden" aria-label="Download" onClick={() => downloadItems([item])}>
              <Download size={18} />
            </button>
            <FileMenu item={item} />
          </>
        )}
        <button
          className="icon-btn"
          aria-label={fullscreen ? 'Exit full screen' : 'Open full screen'}
          aria-pressed={fullscreen}
          title={fullscreen ? 'Exit full screen' : 'Full screen'}
          onClick={() => setFullscreen((value) => !value)}
        >
          {fullscreen ? <Minimize2 size={18} /> : <Maximize2 size={18} />}
        </button>
        <DialogClose className="icon-btn" aria-label="Close preview">
          <X size={19} />
        </DialogClose>
      </div>
      <div
        className={cn(
          'flex min-h-0 flex-col overflow-y-auto md:flex-row',
          fullscreen && 'flex-1 md:overflow-hidden',
        )}
      >
        <div
          className={cn(
            'flex min-h-[240px] min-w-0 shrink-0 items-center justify-center overflow-hidden bg-muted',
            fullscreen
              ? 'h-[55dvh] md:h-auto md:min-h-0 md:flex-1'
              : 'h-[45dvh] flex-1 md:h-[min(70dvh,620px)]',
          )}
        >
          <Content item={item} startAt={startAt} />
        </div>
        <div className="flex w-full shrink-0 flex-col gap-5 overflow-y-auto border-l p-5 md:w-[290px] md:p-6">
          <h3>Details</h3>
          <dl className="grid gap-4 text-[13px] [&>div]:flex [&>div]:items-center [&>div]:justify-between [&>div]:gap-3 [&_dt]:shrink-0 [&_dt]:text-muted-foreground">
            {owner && (
              <div>
                <dt>Owner</dt>
                <dd className="flex min-w-0 items-center gap-2">
                  <Portrait person={owner} className="size-6" />
                  <span className="truncate">{owner.id === 'me' ? 'Me' : owner.name}</span>
                </dd>
              </div>
            )}
            {details.map(([key, value]) => (
              <div key={key}>
                <dt>{key}</dt>
                <dd>{value}</dd>
              </div>
            ))}
            {!item.trash && (
              <div>
                <dt>Location</dt>
                <dd className="min-w-0">
                  <button
                    className="flex max-w-full items-center gap-1 hover:text-brand-text"
                    onClick={() => (parent ? go('folder', parent.id) : owned ? go('files') : go('shared'))}
                  >
                    <span className="truncate">{parent?.name || (owned ? 'My files' : 'Shared with me')}</span>
                    <ArrowUpRight size={14} />
                  </button>
                </dd>
              </div>
            )}
            {admin.ai && !item.color && !item.trash && (
              <div>
                <dt>AI status</dt>
                <dd>
                  <IndexBadge item={item} />
                </dd>
              </div>
            )}
          </dl>
          {!item.trash && !item.color && (admin.aiDescriptions || owned || item.shareRole === 'editor') && (
            <button
              type="button"
              className="inline-flex w-fit items-center gap-1.5 rounded-md text-[12px] font-medium text-brand-text hover:underline"
              onClick={() => setModal({ kind: 'description', id: item.id })}
            >
              <FileText size={14} />
              Description
            </button>
          )}
          {(item.cover || hasDocumentArt(item)) && item.text && !item.trash && (
            <div className="border-t pt-4">
              <h3 className="mb-2 text-sm">About this file</h3>
              <p className="text-[13px] leading-5 text-muted-foreground">{item.text}</p>
            </div>
          )}
          <div className="mt-auto grid gap-2.5">
            {item.trash ? (
              <>
                <Button onClick={() => restore([item.id])}>
                  <RotateCcw />
                  Restore
                </Button>
                <Button
                  variant="outline"
                  className="text-destructive"
                  onClick={() => setModal({ kind: 'delete', ids: [item.id] })}
                >
                  <Trash2 />
                  Delete forever
                </Button>
              </>
            ) : (
              <>
                {item.color && (
                  <Button variant="outline" onClick={() => go('folder', item.id)}>
                    <FolderOpen />
                    Open folder
                  </Button>
                )}
                {isOffice && (
                  <>
                    <Button variant="outline" onClick={() => go('editor', item.id, { mode: 'view', return: route })}>
                      Open in editor
                    </Button>
                    {canEdit && (
                      <Button onClick={() => go('editor', item.id, { mode: 'edit', return: route })}>
                        <FileText />
                        Edit document
                      </Button>
                    )}
                  </>
                )}
                {admin.ai &&
                  (item.color || indexStatus(item) === 'Indexed' || indexStatus(item) === 'Outdated') && (
                  <Button onClick={() => go('ai', 'chat', { file: item.id })}>
                    <Sparkles />
                    Ask AI about this {item.color ? 'folder' : 'file'}
                  </Button>
                )}
              </>
            )}
          </div>
        </div>
      </div>
    </DialogContent>
  );
}
