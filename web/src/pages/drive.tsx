import { useState, type ReactNode } from 'react';
import { AnimatePresence, motion } from 'framer-motion';
import {
  ArrowRight,
  ChevronDown,
  ChevronRight,
  CloudUpload,
  FilePlus,
  FolderOpen,
  FolderPlus,
  Info,
  Sparkles,
  Trash2,
  Upload,
} from 'lucide-react';
import { FileCard, FolderCard } from '@/components/file-cards';
import { ActionContextMenu, FileMenu } from '@/components/file-menu';
import {
  CreateFileButton,
  officeFileOptions,
  textFileOption,
} from '@/components/create-file-actions';
import { Empty } from '@/components/common';
import { Button } from '@/components/ui/button';
import { ancestors, type Item } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';
import { pages } from '@/lib/navigation';
import { cn } from '@/utils/cn';
import '@/components/file-cards.css';
import { FileList } from '@/components/file-list';

function AssetSection({ title, more, children }: { title: string; more?: () => void; children: ReactNode }) {
  const [expanded, setExpanded] = useState(true);
  return (
    <section className="asset-section mt-[29px] max-sm:mt-[22px]">
      <div className="flex items-center justify-between">
        <h2>
          <button
            className="inline-flex items-center gap-2"
            onClick={() => setExpanded(!expanded)}
            aria-expanded={expanded}
          >
            {title}
            <ChevronDown
              size={17}
              className={cn('text-muted-foreground transition-transform', !expanded && '-rotate-90')}
            />
          </button>
        </h2>
        {more && (
          <button
            className="text-btn gap-1.5 text-[13px]"
            aria-label={`View all ${title.toLowerCase()}`}
            onClick={more}
          >
            View all
            <ArrowRight size={15} />
          </button>
        )}
      </div>
      <AnimatePresence initial={false}>
        {expanded && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ ease: 'easeInOut', duration: 0.22 }}
          >
            <div className="asset-grid pt-[15px] max-sm:pt-3">{children}</div>
          </motion.div>
        )}
      </AnimatePresence>
    </section>
  );
}

function DriveHeading() {
  const { page, go, items, currentFolder, breadcrumbs } = useWorkspace();
  if (page === 'folders')
    return (
      <h1 className="flex items-center gap-2">
        <button
          className="hidden text-muted-foreground hover:text-foreground sm:block"
          onClick={() => go('files')}
        >
          My files
        </button>
        <ChevronRight size={20} className="hidden text-muted-foreground sm:block" />
        Folders
      </h1>
    );
  if (!currentFolder) return <h1>{pages[page]}</h1>;
  const remoteTrail = breadcrumbs.filter((crumb) => crumb.kind !== 'root' && crumb.id);
  const lastIsCurrent = remoteTrail[remoteTrail.length - 1]?.id === currentFolder.id;
  const path = remoteTrail.length
    ? (lastIsCurrent ? remoteTrail.slice(0, -1) : remoteTrail).map((crumb) => ({
        id: crumb.id!,
        name: crumb.name || 'Untitled',
      }))
    : ancestors(currentFolder, items).map((item) => ({ id: item.id, name: item.name }));
  const sharedFolder = currentFolder.owner !== 'me';
  return (
    <div className="min-w-0">
      <div className="mb-2 flex flex-wrap items-center gap-x-1 gap-y-1.5 text-[13px] text-muted-foreground">
        <button onClick={() => (sharedFolder ? go('shared') : go('files'))} className="hover:text-foreground">
          {sharedFolder ? 'Shared with me' : 'My files'}
        </button>
        <ChevronRight size={13} />
        {path.map((item) => (
          <span className="flex min-w-0 items-center gap-1" key={item.id}>
            <button onClick={() => go('folder', item.id)} className="max-w-32 truncate hover:text-foreground">
              {item.name}
            </button>
            <ChevronRight size={13} />
          </span>
        ))}
      </div>
      <div className="flex items-center gap-1.5">
        <h1 className="truncate">{currentFolder.name}</h1>
        <FileMenu item={currentFolder} />
      </div>
    </div>
  );
}

export function Drive() {
  const {
    page,
    go,
    items,
    active,
    prefs,
    recent,
    currentFolder,
    setModal,
    admin,
    rootId,
    rootLoading,
    directoryLoading,
    directoryError,
    hasMore,
    loadingMore,
    loadMore,
    refreshDirectory,
  } = useWorkspace();
  const [dropping, setDropping] = useState(false);
  const root = page === 'files';
  const directory = root || page === 'folder' || page === 'folders';
  const loading = rootLoading || directoryLoading;
  const children = active.filter((i) => i.parent === (currentFolder?.id ?? rootId ?? ''));
  const folders = children.filter((i) => i.color);
  const bin = items.filter((i) => i.trash);
  const canWrite =
    page === 'files' ||
    page === 'folders' ||
    Boolean(currentFolder && (currentFolder.owner === 'me' || currentFolder.shareRole === 'editor'));

  function filteredItems(): Item[] {
    switch (page) {
      case 'trash':
        return bin;
      case 'recent':
        return recent;
      case 'starred':
        return active.filter((i) => i.starred);
      case 'shared':
        return active.filter((i) => i.sharedRoot);
      default:
        return children.filter((i) => !i.color);
    }
  }
  const files = filteredItems();
  const empty = {
    trash: 'Trash is empty',
    starred: 'No starred files yet',
    recent: 'No recently opened files',
    shared: 'No files shared with you',
  };
  if (page === 'folder' && !currentFolder) {
    if (loading)
      return <Empty icon={FolderOpen} title="Loading folder" message="Fetching this folder's contents." />;
    if (directoryError)
      return (
        <Empty icon={FolderOpen} title="Could not load folder" message={directoryError}>
          <Button className="mt-3" variant="outline" onClick={refreshDirectory}>
            Try again
          </Button>
        </Empty>
      );
    return (
      <Empty icon={FolderOpen} title="Folder unavailable" message="This folder may have been moved to Trash.">
        <Button className="mt-3" onClick={() => go('files')}>
          Go to My files
        </Button>
      </Empty>
    );
  }
  if (directory && directoryError && !folders.length && !files.length)
    return (
      <Empty icon={FolderOpen} title="Could not load files" message={directoryError}>
        <Button className="mt-3" variant="outline" onClick={refreshDirectory}>
          Try again
        </Button>
      </Empty>
    );

  return (
    <ActionContextMenu
      actions={[
        ...(directory && canWrite
          ? [
              {
                label: 'New folder',
                icon: FolderPlus,
                onSelect: () => setModal({ kind: 'create' }),
              },
              {
                label: 'New file',
                icon: FilePlus,
                children: [
                  {
                    label: textFileOption.menuLabel,
                    icon: textFileOption.icon,
                    onSelect: () => setModal({ kind: 'create-file', format: 'text' }),
                  },
                  {
                    label: 'Office document',
                    icon: FilePlus,
                    children: officeFileOptions.map((option) => ({
                      label: option.menuLabel,
                      icon: option.icon,
                      onSelect: () => setModal({ kind: 'create-file', format: option.format }),
                    })),
                  },
                ],
              },
              {
                label: 'Upload files',
                icon: Upload,
                onSelect: () => setModal({ kind: 'upload' }),
                break: true,
              },
            ]
          : []),
        ...(currentFolder
          ? [
              {
                label: 'Folder details',
                icon: Info,
                onSelect: () => setModal({ kind: 'preview', id: currentFolder.id }),
              },
            ]
          : []),
        ...(admin.ai
          ? [
              {
                label: currentFolder ? 'Ask AI about this folder' : 'Open AI Search',
                icon: Sparkles,
                break: !currentFolder,
                onSelect: () =>
                  go(
                    'ai',
                    currentFolder ? 'chat' : 'files',
                    currentFolder ? { file: currentFolder.id } : undefined,
                  ),
              },
            ]
          : []),
      ]}
    >
      <div
        className="page min-h-full"
        onDragOver={(event) => {
          if (!canWrite || !event.dataTransfer.types.includes('Files')) return;
          event.preventDefault();
          if (directory) setDropping(true);
        }}
        onDragLeave={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node)) setDropping(false);
        }}
        onDrop={(event) => {
          event.preventDefault();
          setDropping(false);
          if (directory && canWrite && event.dataTransfer.files.length)
            setModal({ kind: 'upload', files: Array.from(event.dataTransfer.files) });
        }}
      >
        {dropping && (
          <div className="pointer-events-none fixed inset-5 z-40 flex flex-col items-center justify-center gap-4 rounded-2xl border-2 border-dashed border-primary bg-background/90 text-brand-text backdrop-blur-sm">
            <CloudUpload size={45} />
            <h2>Drop files to upload</h2>
          </div>
        )}
        <div className={cn('page-heading', currentFolder && 'max-sm:flex-wrap')}>
          <DriveHeading />
          {directory && canWrite && (
            <div className="flex shrink-0 gap-[11px] max-sm:gap-2">
              <Button variant="outline" aria-label="New folder" onClick={() => setModal({ kind: 'create' })}>
                <FolderPlus className="size-[17px]" />
                <span className="max-[358px]:hidden">New folder</span>
              </Button>
              <CreateFileButton />
              {page !== 'folders' && (
                <Button className="px-[19px]" onClick={() => setModal({ kind: 'upload' })}>
                  <Upload className="size-[17px]" />
                  Upload
                </Button>
              )}
            </div>
          )}
          {page === 'trash' && bin.length > 0 && (
            <Button
              variant="outline"
              className="text-destructive"
              onClick={() => setModal({ kind: 'delete', ids: bin.map((i) => i.id) })}
            >
              <Trash2 />
              Empty trash
            </Button>
          )}
        </div>
        {page === 'trash' && (
          <p className="mt-2 text-muted-foreground">Items in Trash are kept for {admin.trashDays} days.</p>
        )}
        {page === 'folders' ? (
          <div className="asset-grid mt-8">
            {folders.map((folder) => (
              <FolderCard key={folder.id} item={folder} />
            ))}
          </div>
        ) : (
          directory &&
          folders.length > 0 && (
            <AssetSection title="Folders" more={root && folders.length > 4 ? () => go('folders') : undefined}>
              {folders.slice(0, root ? 4 : undefined).map((folder) => (
                <FolderCard key={folder.id} item={folder} />
              ))}
            </AssetSection>
          )
        )}
        {root && prefs.recent && recent.length > 0 && (
          <AssetSection title="Recent files" more={() => go('recent')}>
            {recent.slice(0, 4).map((item) => (
              <FileCard key={item.id} item={item} recent />
            ))}
          </AssetSection>
        )}
        {directory && !folders.length && (!files.length || page === 'folders') ? (
          <Empty
            icon={FolderOpen}
            title={
              loading ? 'Loading files' : page === 'folders' ? 'No folders yet' : 'This folder is empty'
            }
            message={
              loading
                ? 'Fetching your workspace.'
                : page === 'folders'
                  ? 'Create a folder to organize your files.'
                  : 'Drop files here or use Upload to add your first file.'
            }
          />
        ) : (
          page !== 'folders' && (
            <>
              <FileList
                items={files}
                heading={directory ? 'All files' : undefined}
                emptyMessage={empty[page as keyof typeof empty]}
              />
              {directory && hasMore && (
                <div className="mt-6 flex justify-center">
                  <Button variant="outline" disabled={loadingMore} onClick={() => void loadMore()}>
                    {loadingMore ? 'Loading…' : 'Load more files'}
                  </Button>
                </div>
              )}
            </>
          )
        )}
      </div>
    </ActionContextMenu>
  );
}
