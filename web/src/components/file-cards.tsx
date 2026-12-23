import { useId, useState } from 'react';
import { CheckCircle2, CircleAlert, CircleMinus, Clock3, LoaderCircle, Play, Star } from 'lucide-react';
import { FileIcon, folderIcons, folderVars } from './graphics';
import { DocumentArt, hasDocumentArt } from './document-art';
import { FileContextMenu, FileMenu } from './file-menu';
import { Checkbox } from './ui/checkbox';
import { category, fileCount, humanSize, indexStatus, timeAgo, type Item } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';
import { usePreviewUrl } from '@/lib/storage';
import { cn } from '@/utils/cn';

export function FolderCard({ item }: { item: Item }) {
  const { active, openItem } = useWorkspace();
  const count = active.filter((i) => i.parent === item.id).length;
  const Icon = folderIcons[item.icon || 'folder'];
  const gradient = useId();
  return (
    <FileContextMenu item={item}>
      <div className="folder-card" style={folderVars(item.color!)}>
        <button className="folder-hit" type="button" onClick={() => openItem(item)}>
          <span className="sr-only">Open </span>
          <svg
            className="folder-back"
            viewBox="0 0 260 144"
            fill="none"
            preserveAspectRatio="none"
            aria-hidden="true"
          >
            <defs>
              <linearGradient id={gradient} x2="0.15" y2="1" x1="0" y1="0">
                <stop stopColor="var(--tab)" />
                <stop offset=".62" stopColor="var(--shade)" />
              </linearGradient>
            </defs>
            <path
              d="M1 15C1 5.5 6.5 0 16 0h60c9 0 11 1.6 17 8.2l3.2 3.5c3.3 3.8 6.6 5.3 13.8 5.3h133c10.5 0 16 5.5 16 16v94c0 9-6.5 16-16 16H17C7.8 143 1 136.3 1 127Z"
              fill={`url(#${gradient})`}
            />
          </svg>
          {count > 0 && (
            <span className="folder-pages" aria-hidden="true">
              <i />
              <i />
            </span>
          )}
          <span className="folder-front">
            <Icon className="folder-glyph" size={23} />
            <span className="folder-details">
              <span className="folder-title truncate">{item.name}</span>
              <span className="folder-count">
                {count === 0
                  ? 'Empty'
                  : active.some((i) => i.parent === item.id && i.color)
                    ? `${count} items`
                    : fileCount(count)}
              </span>
            </span>
            {item.starred && <Star className="absolute right-4 bottom-4" fill="currentColor" size={15} />}
          </span>
        </button>
        <FileMenu item={item} className="folder-more" />
      </div>
    </FileContextMenu>
  );
}

export function IndexBadge({ item }: { item: Item }) {
  const status = indexStatus(item);
  return (
    <span
      className={cn(
        'index-badge',
        status === 'Indexed' && 'ready',
        status === 'Outdated' && 'outdated',
        status === 'Indexing' && 'working',
        status === 'Failed' && 'failed',
      )}
    >
      {status === 'Indexed' ? (
        <CheckCircle2 size={14} />
      ) : status === 'Outdated' ? (
        <Clock3 size={14} />
      ) : status === 'Indexing' ? (
        <LoaderCircle size={14} className="animate-spin" />
      ) : status === 'Failed' ? (
        <CircleAlert size={14} />
      ) : (
        status === 'Not indexed' && <CircleMinus size={14} />
      )}
      {status}
    </span>
  );
}

export function FileCard({
  item,
  selected,
  toggleSelection,
  recent = false,
}: {
  item: Item;
  selected?: boolean;
  toggleSelection?: () => void;
  recent?: boolean;
}) {
  const { openItem, items, prefs } = useWorkspace();
  const source = usePreviewUrl(item);
  const type = category(item);
  const [unavailable, setUnavailable] = useState(false);
  const visual = !unavailable && (item.cover || (type === 'Image' && source));
  const size = item.color
    ? fileCount(items.filter((i) => i.parent === item.id && !i.trash).length)
    : humanSize(item.size);
  return (
    <FileContextMenu item={item}>
      <article className={cn('file-card', selected && 'is-checked')}>
        <button className="file-card-link" onClick={() => openItem(item)}>
          <span className="sr-only">{item.color ? 'Open ' : 'Preview '}</span>
          <span className="thumbnail" aria-hidden="true">
            {visual ? (
              <img
                src={source}
                className={cn('h-full w-full object-cover', item.id === 'reel' && 'coast-thumb')}
                alt=""
                draggable={false}
                onError={() => setUnavailable(true)}
              />
            ) : hasDocumentArt(item) ? (
              <DocumentArt item={item} />
            ) : item.text && ['Document', 'PDF', 'Spreadsheet', 'Presentation'].includes(type) ? (
              <span className="paper-thumb">
                <strong className="truncate">{item.name.split('.')[0]}</strong>
                <span>{item.text.slice(0, 240)}</span>
                <i />
                <i />
                <i />
              </span>
            ) : (
              <FileIcon item={item} size={56} />
            )}
            {type === 'Video' && visual && (
              <span className="video-play">
                <Play size={17} fill="currentColor" stroke="none" />
              </span>
            )}
          </span>
          <span className="file-caption">
            <FileIcon item={item} size={27} />
            <span className="min-w-0">
              <span className="block truncate font-[565]" title={item.name}>
                {item.name}
              </span>
              <span className="file-meta">
                {size}
                <span className="size-[3px] shrink-0 rounded-full bg-current opacity-60" />
                {timeAgo((recent && item.opened) || item.modified, prefs.timezone)}
              </span>
            </span>
          </span>
        </button>
        {toggleSelection && (
          <Checkbox
            className="grid-select"
            checked={selected}
            onCheckedChange={toggleSelection}
            aria-label={`Select ${item.name}`}
          />
        )}
        <FileMenu item={item} className="file-more" />
      </article>
    </FileContextMenu>
  );
}
