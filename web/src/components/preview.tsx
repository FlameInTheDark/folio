import { useState } from 'react';
import {
  ArrowUpRight,
  Download,
  FolderOpen,
  Maximize2,
  RotateCcw,
  Share2,
  Sparkles,
  Star,
  Trash2,
  X,
} from 'lucide-react';
import { DialogClose, DialogContent, DialogTitle } from './ui/dialog';
import { Button } from './ui/button';
import { FileIcon, Portrait } from './graphics';
import { DocumentArt, hasDocumentArt } from './document-art';
import { IndexBadge } from './file-cards';
import { FileMenu } from './file-menu';
import {
  category,
  dateLabel,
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

function Content({ item }: { item: Item }) {
  const url = usePreviewUrl(item, true);
  const type = category(item);
  const [zoom, setZoom] = useState(false);
  const [unavailable, setUnavailable] = useState(false);
  if (item.uploaded && type === 'PDF' && url) {
    return <iframe title={item.name} className="h-full min-h-80 w-full" src={url} />;
  }
  if (!unavailable && type === 'Video' && url)
    return (
      <video
        poster={item.cover}
        src={url}
        controls
        playsInline
        autoPlay
        muted
        onError={() => setUnavailable(true)}
        className="max-h-full w-full"
      />
    );
  if (!unavailable && type === 'Audio' && url)
    return <audio src={url} controls onError={() => setUnavailable(true)} className="max-w-full" />;
  if (!unavailable && url && (type === 'Image' || item.cover))
    return (
      <div className="relative grid h-full w-full place-items-center overflow-auto">
        <button
          onClick={() => setZoom(!zoom)}
          className={cn('h-full overflow-auto', zoom ? 'w-full cursor-zoom-out' : 'max-w-full cursor-zoom-in')}
          aria-label={zoom ? 'Zoom out' : 'Zoom in'}
        >
          <img
            className={cn('mx-auto', zoom ? 'max-h-none max-w-none' : 'max-h-full max-w-full object-contain')}
            src={url}
            alt={item.name}
            onError={() => setUnavailable(true)}
          />
        </button>
        <button
          className="icon-btn absolute top-3 right-3 bg-background/80 hover:bg-background"
          aria-label="Full size"
          onClick={() => setZoom(!zoom)}
        >
          <Maximize2 size={16} />
        </button>
      </div>
    );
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
  if (item.text && !item.color)
    return (
      <div className="h-full w-full overflow-auto p-4 sm:p-9">
        <div className="mx-auto min-h-full max-w-[600px] bg-background px-[8%] py-10 shadow-sm sm:py-14">
          <h2 className="line-clamp-any mb-7 text-[23px] leading-tight">{item.name.replace(/\.[^.]+$/, '')}</h2>
          <div className="line-clamp-any text-[15px] leading-7 whitespace-pre-wrap text-ink">{item.text}</div>
        </div>
      </div>
    );
  return (
    <div className="grid justify-items-center gap-4 p-6 text-center text-muted-foreground">
      <FileIcon item={item} size={84} />
      {!item.color && <span>Download this file to see its contents.</span>}
    </div>
  );
}

export function FilePreview({ item }: { item: Item }) {
  const { active, members, items, downloadItems, go, toggle, admin, setModal, restore, prefs } = useWorkspace();
  const owner = members.find((person) => person.id === item.owner);
  const parent = items.find((i) => i.id === item.parent);
  const children = item.color ? nestedItems([item.id], item.trash ? items : active).filter((i) => !i.color) : [];
  const details = [
    ['Type', category(item)],
    ['Size', humanSize(item.color ? totalBytes(children) : item.size)],
    ['Modified', dateLabel(item.modified, prefs.timezone, true)],
  ];
  if (item.color) details.push(['Contents', fileCount(children.length)]);
  return (
    <DialogContent
      aria-describedby={undefined}
      showCloseButton={false}
      className="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(1100px,94vw)]"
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
            <button
              className="icon-btn max-sm:hidden"
              aria-label="Share"
              onClick={() => setModal({ kind: 'share', id: item.id })}
            >
              <Share2 size={17} />
            </button>
            <button className="icon-btn max-sm:hidden" aria-label="Download" onClick={() => downloadItems([item])}>
              <Download size={18} />
            </button>
            <FileMenu item={item} />
          </>
        )}
        <DialogClose className="icon-btn" aria-label="Close preview">
          <X size={19} />
        </DialogClose>
      </div>
      <div className="flex min-h-0 flex-col overflow-y-auto md:flex-row">
        <div className="flex h-[45dvh] min-h-[240px] flex-1 shrink-0 items-center justify-center overflow-hidden bg-muted md:h-[min(70dvh,620px)]">
          <Content item={item} />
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
                    onClick={() => (parent ? go('folder', parent.id) : go('files'))}
                  >
                    <span className="truncate">{parent?.name || 'My files'}</span>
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
                {admin.ai && (item.color || indexStatus(item) === 'Indexed') && (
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
