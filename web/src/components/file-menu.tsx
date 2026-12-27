import { Fragment, useState, type ElementType, type ReactNode } from 'react';
import {
  Download,
  Ellipsis,
  Eye,
  FileText,
  FolderInput,
  FolderOpen,
  Info,
  MessageCircle,
  PenLine,
  Pin,
  PinOff,
  RotateCcw,
  Settings2,
  Share2,
  Sparkles,
  Star,
  StarOff,
  Trash2,
  type LucideIcon,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuSub,
  ContextMenuSubContent,
  ContextMenuSubTrigger,
  ContextMenuTrigger,
} from '@/components/ui/context-menu';
import { cn } from '@/utils/cn';
import { category, extension, indexStatus, supportsArchivePreview, type Item } from '@/lib/files';
import { fileApiError, indexFile } from '@/lib/file-api';
import { useWorkspace } from '@/lib/workspace';

type MenuParts = { Item: ElementType; Separator: ElementType };

const dropdownParts: MenuParts = { Item: DropdownMenuItem, Separator: DropdownMenuSeparator };
const contextParts: MenuParts = { Item: ContextMenuItem, Separator: ContextMenuSeparator };

/** The action list is shared by the "..." button and by right-click menus. */
const editableTextExtensions = new Set([
  'txt', 'md', 'markdown', 'csv', 'tsv', 'json', 'log', 'yaml', 'yml', 'xml', 'html', 'htm',
  'css', 'js', 'ts', 'tsx', 'jsx', 'go', 'py', 'rs', 'java', 'sql', 'toml', 'ini', 'conf',
]);

export function FileActionItems({ item, parts }: { item: Item; parts: MenuParts }) {
  const { toggle, trash, restore, downloadItems, setModal, openItem, go, admin, update, editor, route } = useWorkspace();
  const { Item, Separator } = parts;
  const ext = extension(item.name);
  const isOffice = Boolean(!item.color && editor.enabled && editor.extensions?.includes(ext));
  const isEditableText = Boolean(
    !item.color &&
      !isOffice &&
      (editableTextExtensions.has(ext) || item.mime?.startsWith('text/') || item.mime === 'application/json'),
  );
  const id = item.id;
  const status = indexStatus(item);
  const owned = item.owner === 'me';
  const canEdit = owned || item.shareRole === 'editor';
  if (item.trash) {
    return (
      <>
        <Item onSelect={() => restore([id])}>
          <RotateCcw />
          Restore
        </Item>
        <Item variant="destructive" onSelect={() => setModal({ kind: 'delete', ids: [id] })}>
          <Trash2 />
          Delete forever
        </Item>
      </>
    );
  }
  return (
    <>
      <Item onSelect={() => openItem(item)}>
        {item.color ? <FolderOpen /> : <Eye />}
        {item.color ? 'Open folder' : 'Preview'}
      </Item>
      {!item.color && (
        <Item onSelect={() => setModal({ kind: 'metadata', id })}>
          <Info />
          File info
        </Item>
      )}
      {admin.ai && (item.color || status === 'Indexed' || status === 'Outdated') && (
        <Item onSelect={() => go('ai', 'chat', { file: id })}>
          <MessageCircle />
          Ask AI
        </Item>
      )}
      {isOffice && (
        <>
          <Item onSelect={() => go('editor', id, { mode: 'view', return: route })}>
            <Eye />
            Open in editor
          </Item>
          {canEdit && (
            <Item onSelect={() => go('editor', id, { mode: 'edit', return: route })}>
              <PenLine />
              Edit in editor
            </Item>
          )}
        </>
      )}
      {isEditableText && canEdit && (
        <Item onSelect={() => go('editor', id, { mode: 'text', return: route })}>
          <PenLine />
          Edit text file
        </Item>
      )}
      {!item.color && (admin.aiDescriptions || owned || item.shareRole === 'editor') && (
        <Item onSelect={() => setModal({ kind: 'description', id })}>
          <FileText />
          Description
        </Item>
      )}
      {admin.ai &&
        canEdit &&
        (category(item) !== 'Archive' || supportsArchivePreview(item.name, item.mime)) &&
        (status === 'Failed' || status === 'Outdated' || status === 'Not indexed') && (
        <Item
          onSelect={() => {
            void indexFile(id)
              .then(() => {
                update([id], { indexStatus: 'pending' });
                toast.success(status === 'Outdated' ? 'Reindexing for AI Search' : 'Indexing for AI Search');
              })
              .catch((error: unknown) => {
                toast.error(fileApiError(error, 'Could not start AI indexing. Please try again.'));
              });
          }}
        >
          <Sparkles />
          {status === 'Failed'
            ? 'Retry AI indexing'
            : status === 'Outdated'
              ? 'Reindex for AI Search'
              : 'Index for AI Search'}
        </Item>
      )}
      {owned && (
        <Item onSelect={() => setModal({ kind: 'share', id })}>
          <Share2 />
          Share
        </Item>
      )}
      <Item onSelect={() => downloadItems([item])}>
        <Download />
        Download
      </Item>
      <Separator />
      <Item onSelect={() => toggle(item, 'starred')}>
        {item.starred ? <StarOff /> : <Star />}
        {item.starred ? 'Remove from Starred' : 'Add to Starred'}
      </Item>
      {item.color && (
        <Item onSelect={() => toggle(item, 'pinned')}>
          {item.pinned ? <PinOff /> : <Pin />}
          {item.pinned ? 'Unpin folder' : 'Pin to sidebar'}
        </Item>
      )}
      {owned && (
        <>
          <Item onSelect={() => setModal({ kind: 'rename', id })}>
            <PenLine />
            {item.color ? 'Edit folder' : 'Rename'}
          </Item>
          <Item onSelect={() => setModal({ kind: 'move', ids: [id] })}>
            <FolderInput />
            Move to...
          </Item>
          {item.color && (
            <Item onSelect={() => setModal({ kind: 'ingestion', id })}>
              <Settings2 />
              Ingestion settings
            </Item>
          )}
        </>
      )}
      {item.color && (
        <Item onSelect={() => setModal({ kind: 'preview', id })}>
          <Info />
          Folder details
        </Item>
      )}
      {owned && (
        <>
          <Separator />
          <Item variant="destructive" onSelect={() => trash([id])}>
            <Trash2 />
            Move to Trash
          </Item>
        </>
      )}
    </>
  );
}

export function FileMenu({ item, className }: { item: Item; className?: string }) {
  const [open, setOpen] = useState(false);
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <button
          className={cn('icon-btn', className)}
          aria-label={`Actions for ${item.name}`}
          onClick={(event) => event.stopPropagation()}
        >
          <Ellipsis size={19} />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        sideOffset={5}
        onClick={(event) => event.stopPropagation()}
        onCloseAutoFocus={(event) => event.preventDefault()}
      >
        <FileActionItems item={item} parts={dropdownParts} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Right-click menu with the same actions as the "..." button. */
export function FileContextMenu({
  item,
  children,
  className,
}: {
  item: Item;
  children: ReactNode;
  className?: string;
}) {
  return (
    <ContextMenu>
      <ContextMenuTrigger asChild onContextMenu={(event) => event.stopPropagation()}>
        {children}
      </ContextMenuTrigger>
      <ContextMenuContent className={className} onCloseAutoFocus={(event) => event.preventDefault()}>
        <FileActionItems item={item} parts={contextParts} />
      </ContextMenuContent>
    </ContextMenu>
  );
}

export type MenuAction = {
  label: string;
  icon?: LucideIcon;
  onSelect?: () => void;
  danger?: boolean;
  break?: boolean;
  children?: MenuAction[];
};

const blockedTarget =
  'button, a, input, textarea, select, [role="button"], [role="combobox"], [role="menuitem"], [role="option"], tr, .file-card, .folder-card';

/** Right-click menu for a region that is not a single file or folder. */
function ContextMenuActions({ actions }: { actions: MenuAction[] }) {
  return (
    <>
      {actions.map((action) => (
        <Fragment key={action.label}>
          {action.break && <ContextMenuSeparator />}
          {action.children?.length ? (
            <ContextMenuSub>
              <ContextMenuSubTrigger>
                {action.icon && <action.icon />}
                {action.label}
              </ContextMenuSubTrigger>
              <ContextMenuSubContent>
                <ContextMenuActions actions={action.children} />
              </ContextMenuSubContent>
            </ContextMenuSub>
          ) : (
            <ContextMenuItem
              variant={action.danger ? 'destructive' : 'default'}
              onSelect={action.onSelect}
            >
              {action.icon && <action.icon />}
              {action.label}
            </ContextMenuItem>
          )}
        </Fragment>
      ))}
    </>
  );
}

export function ActionContextMenu({
  actions,
  children,
  ignore,
}: {
  actions: MenuAction[];
  children: ReactNode;
  ignore?: string;
}) {
  const [open, setOpen] = useState(false);
  const [blocked, setBlocked] = useState(false);
  return (
    <div
      className="contents"
      onContextMenuCapture={(event) =>
        setBlocked(Boolean((event.target as HTMLElement).closest(ignore ?? blockedTarget)))
      }
    >
      <ContextMenu open={open && !blocked} onOpenChange={setOpen}>
        <ContextMenuTrigger asChild>{children}</ContextMenuTrigger>
        <ContextMenuContent onCloseAutoFocus={(event) => event.preventDefault()}>
          <ContextMenuActions actions={actions} />
        </ContextMenuContent>
      </ContextMenu>
    </div>
  );
}
