import { useCallback, useEffect, useState } from 'react';
import {
  ChevronRight,
  Clock3,
  Download,
  Eye,
  FolderOpen,
  Globe2,
  LockKeyhole,
  UsersRound,
} from 'lucide-react';
import { toast } from 'sonner';
import { FileIcon, Logo } from '@/components/graphics';
import { AudioPreview } from '@/components/audio-player';
import { VideoPreview } from '@/components/video-player';
import { Markdown } from '@/components/markdown';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose, DialogContent, DialogTitle } from '@/components/ui/dialog';
import type { PublicShareNode } from '@/lib/api/models/public-share-node';
import {
  colors,
  category,
  dateLabel,
  extension,
  humanSize,
  timeAgo,
  type FolderColor,
  type Item,
} from '@/lib/files';
import {
  downloadShareLinkFile,
  listShareLinkChildren,
  resolveShareLink,
  shareLinkApiError,
  shareLinkErrorStatus,
  type PublicShare,
  type ResponseListing,
} from '@/lib/share-links';
import { useWorkspace } from '@/lib/workspace';
import { Login } from './login';

const TEXT_EXTENSIONS = new Set([
  'txt',
  'md',
  'markdown',
  'csv',
  'tsv',
  'json',
  'log',
  'yaml',
  'yml',
  'xml',
  'html',
  'htm',
  'css',
  'js',
  'ts',
  'tsx',
  'jsx',
  'go',
  'py',
  'rs',
  'java',
  'sql',
  'toml',
  'ini',
  'conf',
]);

function nodeToItem(node: PublicShareNode): Item {
  const container = node.kind === 'folder' || node.kind === 'root';
  const color =
    node.color && Object.prototype.hasOwnProperty.call(colors, node.color)
      ? (node.color as FolderColor)
      : 'apricot';
  const modified = node.modified_at ? Date.parse(node.modified_at) : NaN;
  return {
    id: node.id ?? '',
    name: node.name ?? 'Untitled',
    parent: '',
    size: container ? 0 : node.size_bytes ?? 0,
    owner: 'shared',
    modified: Number.isFinite(modified) ? modified : Date.now(),
    color: container ? color : undefined,
    icon: container ? 'folder' : undefined,
    remote: true,
    mime: node.mime_type || undefined,
  };
}

function isTextPreviewable(node: PublicShareNode) {
  const mime = (node.mime_type ?? '').toLowerCase();
  return (
    TEXT_EXTENSIONS.has(extension(node.name ?? '')) ||
    mime.startsWith('text/') ||
    mime === 'application/json' ||
    mime.endsWith('+json') ||
    mime === 'application/xml' ||
    mime.endsWith('+xml')
  );
}

function isMarkdownNode(node: PublicShareNode) {
  const ext = extension(node.name ?? '');
  return ext === 'md' || ext === 'markdown' || (node.mime_type ?? '').toLowerCase().includes('markdown');
}

function expiryLabel(share: PublicShare): string {
  if (!share.expires_at) return 'Never expires';
  const parsed = Date.parse(share.expires_at);
  if (!Number.isFinite(parsed) || parsed <= Date.now()) return 'Expired';
  return `Expires ${dateLabel(parsed, undefined, true)}`;
}

function LoadingScreen() {
  return (
    <main className="grid min-h-dvh place-items-center bg-background" aria-busy="true">
      <div className="flex flex-col items-center gap-4 text-muted-foreground">
        <Logo />
        <div className="flex items-center gap-2 text-sm">
          <span className="size-4 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-foreground" />
          Loading shared link...
        </div>
      </div>
    </main>
  );
}

function NodeRow({
  node,
  onOpen,
  onDownload,
}: {
  node: PublicShareNode;
  onOpen: () => void;
  onDownload?: () => void;
}) {
  const item = nodeToItem(node);
  const folder = node.kind === 'folder' || node.kind === 'root';
  return (
    <div className="flex items-center gap-3 border-b px-1 py-3.5 last:border-b-0">
      <button className="flex min-w-0 flex-1 items-center gap-3 text-left" onClick={onOpen}>
        <FileIcon item={item} size={26} />
        <span className="min-w-0 flex-1">
          <span className="block truncate font-[560]">{item.name}</span>
          <span className="mt-0.5 block text-[12px] text-muted-foreground">
            {folder ? 'Folder' : humanSize(item.size)} · {timeAgo(item.modified)}
          </span>
        </span>
      </button>
      {!folder && onDownload && (
        <button className="icon-btn" aria-label={`Download ${item.name}`} onClick={onDownload}>
          <Download size={17} />
        </button>
      )}
    </div>
  );
}

export function SharedLinkPage() {
  const { section, authStatus } = useWorkspace();
  const token = section.trim();
  const [state, setState] = useState<'loading' | 'ready' | 'login' | 'error'>('loading');
  const [error, setError] = useState('');
  const [share, setShare] = useState<PublicShare | null>(null);
  const [trail, setTrail] = useState<PublicShareNode[]>([]);
  const [currentFolder, setCurrentFolder] = useState<PublicShareNode | null>(null);
  const [listing, setListing] = useState<ResponseListing>({ folders: [], files: [] });
  const [folderLoading, setFolderLoading] = useState(false);
  const [nextCursor, setNextCursor] = useState('');
  const [loadingMore, setLoadingMore] = useState(false);
  const [previewNode, setPreviewNode] = useState<PublicShareNode | null>(null);
  const [previewUrl, setPreviewUrl] = useState('');
  const [previewText, setPreviewText] = useState('');
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState('');

  useEffect(() => {
    if (!token) {
      setState('error');
      setError('This share link is missing a token.');
      return;
    }
    if (authStatus === 'loading') return;
    let cancelled = false;
    setState('loading');
    setError('');
    setShare(null);
    setPreviewNode(null);
    void (async () => {
      try {
        const resolved = await resolveShareLink(token);
        if (cancelled) return;
        const root = resolved.root;
        if (!root?.id) throw new Error('The shared item is unavailable.');
        setShare(resolved);
        if (root.kind === 'folder') {
          setTrail([root]);
          setCurrentFolder(root);
          const children = await listShareLinkChildren(token, root.id);
          if (cancelled) return;
          setListing(children);
          setNextCursor(children.next_cursor ?? '');
        } else {
          setTrail([]);
          setCurrentFolder(null);
          setListing({ folders: [], files: [] });
          setNextCursor('');
        }
        setState('ready');
      } catch (err) {
        if (cancelled) return;
        if (shareLinkErrorStatus(err) === 401) {
          setState('login');
          return;
        }
        setState('error');
        setError(shareLinkApiError(err, 'Could not open this shared link.'));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [authStatus, token]);

  async function loadFolder(folder: PublicShareNode, nextTrail: PublicShareNode[]) {
    if (!folder.id) return;
    setFolderLoading(true);
    try {
      const children = await listShareLinkChildren(token, folder.id);
      setListing(children);
      setNextCursor(children.next_cursor ?? '');
      setCurrentFolder(folder);
      setTrail(nextTrail);
    } catch (err) {
      toast.error(shareLinkApiError(err, 'Could not load this folder.'));
    } finally {
      setFolderLoading(false);
    }
  }

  async function loadMore() {
    if (!currentFolder?.id || !nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const next = await listShareLinkChildren(token, currentFolder.id, 50, nextCursor);
      setListing((current) => ({
        folders: [...(current.folders ?? []), ...(next.folders ?? [])],
        files: [...(current.files ?? []), ...(next.files ?? [])],
        next_cursor: next.next_cursor,
      }));
      setNextCursor(next.next_cursor ?? '');
    } catch (err) {
      toast.error(shareLinkApiError(err, 'Could not load more files.'));
    } finally {
      setLoadingMore(false);
    }
  }

  async function downloadNode(node: PublicShareNode) {
    if (!node.id) return;
    try {
      const response = await downloadShareLinkFile(token, node.id, false);
      if (!response.url) throw new Error('Download unavailable.');
      const link = document.createElement('a');
      link.href = response.url;
      link.target = '_blank';
      link.rel = 'noopener';
      document.body.appendChild(link);
      link.click();
      link.remove();
    } catch (err) {
      toast.error(shareLinkApiError(err, 'Could not download this file.'));
    }
  }

  const loadPreview = useCallback(
    async (node: PublicShareNode) => {
      if (!node.id) return;
      setPreviewNode(node);
      setPreviewUrl('');
      setPreviewText('');
      setPreviewError('');
      setPreviewLoading(true);
      try {
        const response = await downloadShareLinkFile(token, node.id, true);
        if (!response.url) throw new Error('Preview is unavailable.');
        setPreviewUrl(response.url);
        if (isTextPreviewable(node)) {
          const fetched = await fetch(response.url);
          if (!fetched.ok) throw new Error('Preview is unavailable.');
          setPreviewText(await fetched.text());
        }
      } catch (err) {
        setPreviewError(shareLinkApiError(err, 'This preview is unavailable.'));
      } finally {
        setPreviewLoading(false);
      }
    },
    [token],
  );

  if (state === 'login') {
    if (authStatus === 'authenticated') return <LoadingScreen />;
    return <Login />;
  }
  if (state === 'loading') return <LoadingScreen />;
  if (state === 'error' || !share?.root) {
    return (
      <main className="grid min-h-dvh place-items-center bg-background px-6">
        <div className="flex max-w-sm flex-col items-center gap-4 text-center">
          <Logo />
          <h1 className="text-2xl">Shared link unavailable</h1>
          <p className="text-[14px] leading-6 text-muted-foreground">{error || 'This link is invalid or expired.'}</p>
          <Button onClick={() => (window.location.hash = authStatus === 'authenticated' ? '/files' : '/login')}>
            {authStatus === 'authenticated' ? 'Go to My files' : 'Go to sign in'}
          </Button>
        </div>
      </main>
    );
  }

  const root = share.root;
  const sharedFile = root.kind === 'file';
  const previewItem = previewNode ? nodeToItem(previewNode) : null;
  const previewType = previewItem ? category(previewItem) : 'Other';
  const previewMarkdown = previewNode ? isMarkdownNode(previewNode) : false;

  return (
    <main className="min-h-dvh bg-muted/35">
      <div className="mx-auto flex min-h-dvh w-full max-w-[1020px] flex-col px-4 py-5 sm:px-8 sm:py-8">
        <header className="flex flex-wrap items-center justify-between gap-3">
          <Logo />
          <div className="flex flex-wrap items-center gap-2 text-[12px]">
            <span className="inline-flex items-center gap-1.5 rounded-full border bg-background px-2.5 py-1 font-medium">
              {share.mode === 'everyone' ? <Globe2 size={13} /> : <UsersRound size={13} />}
              {share.mode === 'everyone' ? 'Anyone with link' : 'Permitted members'}
            </span>
            <span className="inline-flex items-center gap-1.5 rounded-full border bg-background px-2.5 py-1 text-muted-foreground">
              <Clock3 size={13} />
              {expiryLabel(share)}
            </span>
          </div>
        </header>

        <section className="mt-8 flex-1 overflow-hidden rounded-2xl border bg-background shadow-sm">
          <div className="border-b px-5 py-5 sm:px-7">
            {share.owner_name && (
              <p className="mb-1 text-[12px] uppercase tracking-wide text-muted-foreground">
                Shared by {share.owner_name}
              </p>
            )}
            {sharedFile ? (
              <div className="flex flex-wrap items-center gap-3">
                <FileIcon item={nodeToItem(root)} size={34} />
                <div className="min-w-0 flex-1">
                  <h1 className="truncate text-[24px] font-semibold">{root.name}</h1>
                  <p className="mt-1 text-[13px] text-muted-foreground">
                    {humanSize(root.size_bytes ?? 0)} · {nodeToItem(root).modified ? dateLabel(nodeToItem(root).modified, undefined, true) : ''}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <Button variant="outline" onClick={() => void loadPreview(root)}>
                    <Eye size={16} />
                    Preview
                  </Button>
                  <Button onClick={() => void downloadNode(root)}>
                    <Download size={16} />
                    Download
                  </Button>
                </div>
              </div>
            ) : (
              <>
                {trail.length > 0 && (
                  <nav className="mb-3 flex flex-wrap items-center gap-1 text-[13px] text-muted-foreground" aria-label="Folder path">
                    {trail.map((crumb, index) => {
                      const last = index === trail.length - 1;
                      return (
                        <span key={crumb.id} className="inline-flex min-w-0 items-center gap-1">
                          {index > 0 && <ChevronRight size={13} className="shrink-0" />}
                          {last ? (
                            <span className="max-w-56 truncate font-medium text-foreground">{crumb.name}</span>
                          ) : (
                            <button
                              className="max-w-44 truncate hover:text-foreground"
                              onClick={() => void loadFolder(crumb, trail.slice(0, index + 1))}
                            >
                              {crumb.name}
                            </button>
                          )}
                        </span>
                      );
                    })}
                  </nav>
                )}
                <div className="flex items-center gap-3">
                  <FolderOpen size={28} className="shrink-0 text-brand-text" />
                  <div className="min-w-0">
                    <h1 className="truncate text-[24px] font-semibold">{currentFolder?.name || root.name}</h1>
                    <p className="mt-1 text-[13px] text-muted-foreground">
                      {(listing.folders?.length ?? 0) + (listing.files?.length ?? 0)} item
                      {(listing.folders?.length ?? 0) + (listing.files?.length ?? 0) === 1 ? '' : 's'} in this folder
                    </p>
                  </div>
                </div>
              </>
            )}
          </div>

          {!sharedFile && (
            <div className="px-4 py-2 sm:px-6 sm:py-3">
              {folderLoading ? (
                <div className="py-12 text-center text-sm text-muted-foreground">Loading folder...</div>
              ) : !(listing.folders?.length || listing.files?.length) ? (
                <div className="py-12 text-center text-sm text-muted-foreground">This folder is empty.</div>
              ) : (
                <div>
                  {(listing.folders ?? []).map((folder) => (
                    <PublicRow
                      key={folder.id}
                      node={{
                        id: folder.id,
                        kind: 'folder',
                        name: folder.name ?? 'Untitled folder',
                        size_bytes: 0,
                        modified_at: folder.modified_at ?? '',
                        icon: folder.icon,
                        color: folder.color,
                      }}
                      onOpen={() => {
                        const node: PublicShareNode = {
                          id: folder.id,
                          kind: 'folder',
                          name: folder.name ?? 'Untitled folder',
                          size_bytes: 0,
                          modified_at: folder.modified_at ?? '',
                          icon: folder.icon,
                          color: folder.color,
                        };
                        void loadFolder(node, [...trail, node]);
                      }}
                    />
                  ))}
                  {(listing.files ?? []).map((file) => (
                    <PublicRow
                      key={file.id}
                      node={{
                        id: file.id,
                        kind: 'file',
                        name: file.name ?? 'Untitled',
                        size_bytes: file.size_bytes ?? 0,
                        mime_type: file.mime_type ?? '',
                        modified_at: file.modified_at ?? '',
                      }}
                      onOpen={() => {
                        if (!file.id) return;
                        void loadPreview({
                          id: file.id,
                          kind: 'file',
                          name: file.name ?? 'Untitled',
                          size_bytes: file.size_bytes ?? 0,
                          mime_type: file.mime_type ?? '',
                          modified_at: file.modified_at ?? '',
                        });
                      }}
                      onDownload={() => {
                        if (!file.id) return;
                        void downloadNode({
                          id: file.id,
                          kind: 'file',
                          name: file.name ?? 'Untitled',
                          size_bytes: file.size_bytes ?? 0,
                          mime_type: file.mime_type ?? '',
                          modified_at: file.modified_at ?? '',
                        });
                      }}
                    />
                  ))}
                  {nextCursor && (
                    <div className="flex justify-center py-4">
                      <Button variant="outline" disabled={loadingMore} onClick={() => void loadMore()}>
                        {loadingMore ? 'Loading...' : 'Load more'}
                      </Button>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </section>

        <footer className="mt-5 flex items-center justify-center gap-2 text-[12px] text-muted-foreground">
          <LockKeyhole size={13} />
          Shared securely with Folio
        </footer>
      </div>

      <Dialog
        open={!!previewNode}
        onOpenChange={(open) => {
          if (!open) setPreviewNode(null);
        }}
      >
        {previewNode && previewItem && (
          <DialogContent
            showCloseButton={false}
            aria-describedby={undefined}
            className="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(1000px,92vw)]"
          >
            <div className="flex items-center gap-2.5 border-b px-4 py-3.5">
              <FileIcon item={previewItem} size={26} />
              <DialogTitle className="mr-auto min-w-0 truncate text-[16px]!">{previewNode.name}</DialogTitle>
              <Button variant="outline" size="sm" onClick={() => void downloadNode(previewNode)}>
                <Download size={15} />
                Download
              </Button>
              <DialogClose className="icon-btn" aria-label="Close preview">
                ×
              </DialogClose>
            </div>
            <div
              className={`flex min-h-[320px] flex-1 overflow-auto bg-muted/50 ${
                previewType === 'Audio' || previewType === 'Video'
                  ? 'items-stretch p-0'
                  : 'items-center justify-center p-4'
              } ${previewType === 'Video' ? 'h-[min(70dvh,560px)]' : ''}`}
            >
              {previewLoading ? (
                <div className="text-sm text-muted-foreground">Loading preview...</div>
              ) : previewError ? (
                <div className="text-sm text-destructive">{previewError}</div>
              ) : previewType === 'Image' ? (
                <img src={previewUrl} alt={previewNode.name} className="max-h-[70dvh] max-w-full object-contain" />
              ) : previewType === 'Video' ? (
                <VideoPreview item={previewItem} url={previewUrl} />
              ) : previewType === 'Audio' ? (
                <AudioPreview item={previewItem} url={previewUrl} />
              ) : previewType === 'PDF' ? (
                <iframe title={previewNode.name} src={previewUrl} className="h-[70dvh] w-full" />
              ) : isTextPreviewable(previewNode) ? (
                previewMarkdown ? (
                  <div className="preview-markdown max-h-[70dvh] w-full overflow-auto rounded-lg bg-background p-6">
                    <Markdown text={previewText} />
                  </div>
                ) : (
                  <pre className="max-h-[70dvh] w-full overflow-auto rounded-lg bg-background p-5 text-left text-[13px] whitespace-pre-wrap">
                    {previewText}
                  </pre>
                )
              ) : (
                <div className="grid justify-items-center gap-3 p-8 text-center text-sm text-muted-foreground">
                  <FileIcon item={previewItem} size={72} />
                  Download this file to view its contents.
                </div>
              )}
            </div>
          </DialogContent>
        )}
      </Dialog>
    </main>
  );
}

function PublicRow(props: {
  node: PublicShareNode;
  onOpen: () => void;
  onDownload?: () => void;
}) {
  return <NodeRow {...props} />;
}
