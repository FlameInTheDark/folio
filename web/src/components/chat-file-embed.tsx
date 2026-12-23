import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import type { Components } from 'react-markdown';
import { ArrowUpRight, ChevronRight, Copy, FileText } from 'lucide-react';
import { FileIcon } from './graphics';
import { FileContextMenu } from './file-menu';
import { category, humanSize, type Item } from '@/lib/files';
import { getNodeDetails, listAncestors } from '@/lib/file-api';
import { copyText, usePreviewUrl } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import type { Breadcrumb } from '@/lib/api/models/breadcrumb';
import type { NodeDetails } from '@/lib/api/models/node-details';
import { cn } from '@/utils/cn';

type FolioLinkKind = 'file' | 'folder' | 'breadcrumb';

interface FolioFileLink {
  kind: FolioLinkKind;
  id: string;
}

function parseFolioUrl(value?: string | null): FolioFileLink | null {
  if (!value) return null;
  const match = /^folio:\/\/(file|folder|breadcrumb|path)\/(\d{1,20})$/.exec(value.trim());
  if (!match) return null;
  const kind = match[1] === 'path' ? 'breadcrumb' : match[1];
  return { kind: kind as FolioLinkKind, id: match[2] };
}

function childrenText(children: ReactNode): string {
  if (typeof children === 'string' || typeof children === 'number') return String(children);
  if (Array.isArray(children)) return children.map(childrenText).join('');
  if (children && typeof children === 'object' && 'props' in children) {
    return childrenText((children as { props?: { children?: ReactNode } }).props?.children);
  }
  return '';
}

function detailsToItem(details: NodeDetails): Item {
  const isFolder = details.kind === 'folder' || details.kind === 'root';
  return {
    id: details.id ?? '',
    name: details.name ?? 'Untitled',
    parent: details.parent_id ?? '',
    size: details.size_bytes ?? 0,
    owner: details.role === 'owner' ? 'me' : details.owner_id ?? 'me',
    modified: Date.parse(details.modified_at ?? '') || 0,
    remote: true,
    mime: details.mime_type || undefined,
    color: isFolder ? ((details.color as Item['color']) ?? 'apricot') : undefined,
    icon: isFolder ? ((details.icon as Item['icon']) ?? 'folder') : undefined,
    shareRole: details.role,
  };
}

/** Items collected from the current chat turn's citations, used for instant embeds. */
export const ChatFilesContext = createContext<Map<string, Item>>(new Map());

function useNodeItem(id: string, fallbackName?: string) {
  const contextItems = useContext(ChatFilesContext);
  const { active } = useWorkspace();
  const existing = contextItems.get(id) ?? active.find((item) => item.id === id);
  const [loaded, setLoaded] = useState<Item | undefined>(undefined);
  const [failed, setFailed] = useState(false);
  const hasExisting = Boolean(existing);

  useEffect(() => {
    setLoaded(undefined);
    setFailed(false);
  }, [id]);

  useEffect(() => {
    if (hasExisting) {
      setFailed(false);
      return;
    }
    let cancelled = false;
    getNodeDetails(id)
      .then((details) => {
        if (!cancelled) setLoaded(detailsToItem(details));
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });
    return () => {
      cancelled = true;
    };
  }, [id, hasExisting]);

  const item = existing ?? loaded;
  return {
    item,
    failed: failed && !item,
    placeholder: {
      id,
      name: fallbackName?.trim() || 'File',
      parent: '',
      size: 0,
      owner: 'me',
      modified: 0,
    } satisfies Item,
  };
}

export function ChatFileEmbed({
  id,
  label = '',
  variant,
}: {
  id: string;
  label?: string;
  variant: 'card' | 'folder' | 'image';
}) {
  const { openItem } = useWorkspace();
  const { item, failed, placeholder } = useNodeItem(id, label);
  const preview = usePreviewUrl(item ?? placeholder, false);
  const [previewFailed, setPreviewFailed] = useState(false);

  useEffect(() => {
    setPreviewFailed(false);
  }, [preview]);

  if (!item) {
    return (
      <button
        type="button"
        className={cn('chat-file-card', 'is-loading', failed && 'is-missing')}
        disabled
        aria-label={failed ? `File unavailable: ${label || id}` : `Loading ${label || 'file'}`}
      >
        <span className="chat-file-card-icon">
          <FileText size={22} />
        </span>
        <span className="chat-file-card-body">
          <strong>{label || 'File'}</strong>
          <small>{failed ? 'File unavailable' : 'Loading file...'}</small>
        </span>
      </button>
    );
  }

  const isFolder = Boolean(item.color) || category(item) === 'Folder';
  const isImage = !isFolder && (category(item) === 'Image' || Boolean(item.mime?.startsWith('image/')));
  const open = () => openItem(item);
  const meta = isFolder ? 'Folder' : [category(item), humanSize(item.size)].filter(Boolean).join(' \u00b7 ');

  const content =
    (variant === 'image' || variant === 'card') && isImage && !previewFailed ? (
      <button
        type="button"
        className="chat-file-image"
        onClick={open}
        aria-label={`Open image ${item.name}`}
      >
        {preview ? (
          <img
            src={preview}
            alt={label || item.name}
            loading="lazy"
            decoding="async"
            onError={() => setPreviewFailed(true)}
          />
        ) : (
          <span className="chat-file-image-loading">
            <FileIcon item={item} size={34} />
            <span>Loading preview...</span>
          </span>
        )}
        <span className="chat-file-caption">
          <FileIcon item={item} size={19} />
          <span className="min-w-0 flex-1">
            <strong>{item.name}</strong>
            <small>{meta}</small>
          </span>
          <ArrowUpRight size={15} />
        </span>
      </button>
    ) : (
      <button
        type="button"
        className={cn('chat-file-card', variant === 'folder' && 'is-folder')}
        onClick={open}
        aria-label={`Open ${isFolder ? 'folder' : 'file'} ${item.name}`}
      >
        <span className="chat-file-card-icon">
          <FileIcon item={item} size={19} />
        </span>
        <span className="chat-file-card-body">
          <strong>{item.name}</strong>
          <small>{meta}</small>
        </span>
        <ArrowUpRight size={15} className="chat-file-card-arrow" />
      </button>
    );

  return <FileContextMenu item={item}>{content}</FileContextMenu>;
}
export function ChatPathBreadcrumb({ id, label = '' }: { id: string; label?: string }) {
  const { go, openItem, active } = useWorkspace();
  const [crumbs, setCrumbs] = useState<Breadcrumb[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setCrumbs(null);
    setFailed(false);
    listAncestors(id)
      .then((rows) => {
        if (!cancelled) setCrumbs(rows);
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });
    return () => {
      cancelled = true;
    };
  }, [id]);

  if (failed) {
    return <span className="chat-breadcrumb-fallback">{label || 'Path unavailable'}</span>;
  }
  if (!crumbs) {
    return <span className="chat-breadcrumb-fallback">{label || 'Loading path...'}</span>;
  }

  const openCrumb = async (crumb: Breadcrumb) => {
    if (!crumb.id) return;
    if (crumb.kind === 'folder' || crumb.kind === 'root') {
      go('folder', crumb.id);
      return;
    }
    const known = active.find((item) => item.id === crumb.id);
    if (known) {
      openItem(known);
      return;
    }
    try {
      openItem(detailsToItem(await getNodeDetails(crumb.id)));
    } catch {
      /* The breadcrumb segment is no longer accessible. */
    }
  };

  const shared = crumbs.length > 0 && !crumbs.some((crumb) => crumb.kind === 'root');
  const trail = crumbs.filter((crumb) => crumb.kind !== 'root' && Boolean(crumb.id));
  return (
    <nav className="chat-breadcrumb" aria-label={`Path: ${label || 'file path'}`}>
      <button type="button" onClick={() => go(shared ? 'shared' : 'files')}>
        {shared ? 'Shared with me' : 'My files'}
      </button>
      {trail.map((crumb) => (
        <span className="chat-breadcrumb-segment" key={crumb.id}>
          <ChevronRight size={13} aria-hidden="true" />
          <button
            type="button"
            onClick={() => void openCrumb(crumb)}
          >
            {crumb.name || 'Untitled'}
          </button>
        </span>
      ))}
    </nav>
  );
}

function CodeBlock({ children }: { children?: ReactNode }) {
  return (
    <div className="chat-code">
      <button
        type="button"
        className="icon-btn"
        aria-label="Copy code"
        title="Copy code"
        onClick={() => void copyText(childrenText(children).replace(/\n$/, ''), 'Code copied')}
      >
        <Copy size={14} />
      </button>
      <pre>{children}</pre>
    </div>
  );
}

/**
 * Markdown components used in chat answers. Links with the folio:// scheme
 * render file/folder cards, image previews, and clickable breadcrumbs; all
 * other markup behaves like the regular Markdown renderer.
 */
export const chatMarkdownComponents: Components = {
  pre: ({ node: _node, children }) => <CodeBlock>{children}</CodeBlock>,
  a: ({ node: _node, href, children, ...props }) => {
    const target = parseFolioUrl(href);
    if (target) {
      const label = childrenText(children).trim();
      if (target.kind === 'breadcrumb') return <ChatPathBreadcrumb id={target.id} label={label} />;
      return <ChatFileEmbed id={target.id} label={label} variant={target.kind === 'folder' ? 'folder' : 'card'} />;
    }
    return (
      <a {...props} href={href} target="_blank" rel="noreferrer noopener">
        {children}
      </a>
    );
  },
  img: ({ node: _node, src, alt }) => {
    const target = parseFolioUrl(src);
    if (target) {
      return (
        <ChatFileEmbed
          id={target.id}
          label={alt ?? ''}
          variant={target.kind === 'folder' ? 'folder' : 'image'}
        />
      );
    }
    return <img src={src} alt={alt ?? ''} loading="lazy" decoding="async" />;
  },
};
