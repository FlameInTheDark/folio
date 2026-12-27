import { useEffect, useState, type FormEvent } from 'react';
import { Check, ChevronDown, Clock3, Folder, Globe2, Link, Trash2, UserRound, UsersRound, X } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from './ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from './ui/dialog';
import { Label } from './ui/label';
import { Checkbox } from './ui/checkbox';
import { Input } from './ui/input';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from './ui/dropdown-menu';
import { FormDialog } from './form-dialog';
import { folderIcons, MiniFolder, Portrait } from './graphics';
import { FilePreview } from './preview';
import { Upload } from './upload';
import { QuickSearch } from './quick-search';
import {
  ancestors,
  colors,
  fileItemToItem,
  folderItemToItem,
  makeId,
  nestedItems,
  uniqueName,
  type CreateFileFormat,
  type FolderColor,
  type FolderIcon,
  type Item,
} from '@/lib/files';
import {
  createFile,
  createFolder,
  createNodeShareLink,
  deleteNodeShareLink,
  fileApiError,
  getNodeShares,
  listNodeShareLinks,
  removeNodeShare,
  shareNode,
} from '@/lib/file-api';
import type { ResponseNodeShares } from '@/lib/api/models/response-node-shares';
import type { ShareLink } from '@/lib/api/models/share-link';
import { DescriptionDialog } from './description-dialog';
import { IngestionPolicyDialog } from './ingestion-policy-dialog';
import { MetadataDialog } from './metadata-dialog';
import { createFileOption } from './create-file-actions';
import { Choice } from './common';
import { useWorkspace } from '@/lib/workspace';
import { copyText } from '@/lib/storage';
import { cn } from '@/utils/cn';

function EditItem({ item }: { item?: Item }) {
  const { currentFolder, rootId, refreshDirectory, items, setItems, setModal, update, addLog, go } =
    useWorkspace();
  const [name, setName] = useState(item?.name || '');
  const [color, setColor] = useState<FolderColor>(item?.color || 'apricot');
  const [icon, setIcon] = useState<FolderIcon>(item?.icon || 'folder');
  const [busy, setBusy] = useState(false);
  const parent = item?.parent ?? currentFolder?.id ?? rootId ?? '';
  const invalid = /[\\/]/.test(name) || ['.', '..'].includes(name.trim());
  const duplicate =
    uniqueName(
      name.trim(),
      parent,
      items.filter((i) => i.id !== item?.id),
    ) !== name.trim();
  const editingFolder = item?.color || !item;
  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const trimmed = name.trim();
    const data = { name: trimmed, modified: Date.now(), ...(editingFolder && { color, icon }) };
    if (item) {
      update([item.id], data);
      addLog(`Updated ${data.name}`, item.id);
      toast.success('Changes saved');
      setModal(null);
      return;
    }
    if (rootId) {
      setBusy(true);
      try {
        const created = await createFolder({
          parent_id: parent,
          name: trimmed,
          icon,
          color,
        });
        const entry = folderItemToItem(created, parent);
        setItems((prev) => [entry, ...prev]);
        refreshDirectory();
        addLog(`Created ${entry.name}`, entry.id);
        toast.success('Folder created', { action: { label: 'Open', onClick: () => go('folder', entry.id) } });
        setModal(null);
      } catch (error) {
        setBusy(false);
        toast.error(fileApiError(error, 'Could not create the folder. Please try again.'));
      }
      return;
    }
    const entry: Item = { ...data, size: 0, id: makeId(), parent, owner: 'me' };
    setItems((prev) => [entry, ...prev]);
    addLog(`Created ${entry.name}`, entry.id);
    toast.success('Folder created', { action: { label: 'Open', onClick: () => go('folder', entry.id) } });
    setModal(null);
  }

  return (
    <FormDialog
      title={!item ? 'New folder' : item.color ? 'Edit folder' : 'Rename file'}
      submit={busy ? 'Creating...' : item ? 'Save changes' : 'Create folder'}
      onSubmit={save}
      disabled={busy || !name.trim() || invalid || duplicate}
    >
      <div className="field">
        <Label htmlFor="item-name">{editingFolder ? 'Folder' : 'File'} name</Label>
        <Input
          id="item-name"
          placeholder={editingFolder ? 'Untitled folder' : 'Enter a name'}
          value={name}
          maxLength={120}
          onChange={(e) => setName(e.target.value)}
          onFocus={(e) => e.target.select()}
          required
        />
        {(invalid || duplicate) && (
          <p className="text-xs text-destructive">
            {invalid
              ? 'Use a name without slashes or path symbols.'
              : 'This name is already taken in this folder.'}
          </p>
        )}
      </div>
      {editingFolder && (
        <>
          <fieldset className="grid gap-3">
            <legend className="mb-3 font-medium">Color</legend>
            <div className="flex flex-wrap gap-3">
              {(Object.keys(colors) as FolderColor[]).map((c) => (
                <button
                  type="button"
                  key={c}
                  aria-label={colors[c].label}
                  aria-pressed={c === color}
                  style={{ backgroundColor: colors[c].tab, outlineColor: colors[c].tab }}
                  className={cn(
                    'grid size-8 place-items-center rounded-full outline-offset-[3px] transition-transform hover:scale-105',
                    c === color && 'outline-2',
                  )}
                  onClick={() => setColor(c)}
                >
                  {c === color && <Check size={17} className="text-white" />}
                </button>
              ))}
            </div>
          </fieldset>
          <fieldset>
            <legend className="mb-2.5 font-medium">Icon</legend>
            <div className="flex flex-wrap gap-2">
              {(Object.keys(folderIcons) as FolderIcon[]).map((i) => {
                const Icon = folderIcons[i];
                return (
                  <button
                    key={i}
                    aria-label={i}
                    aria-pressed={i === icon}
                    type="button"
                    className={cn(
                      'icon-btn size-9 border max-[410px]:size-8',
                      i === icon && 'border-brand-text bg-brand-light text-brand-text',
                    )}
                    onClick={() => setIcon(i)}
                  >
                    <Icon size={18} />
                  </button>
                );
              })}
            </div>
          </fieldset>
        </>
      )}
    </FormDialog>
  );
}

const textExtensionSuggestions = [
  'txt', 'md', 'go', 'rs', 'ts', 'tsx', 'js', 'jsx', 'py', 'json', 'yaml', 'yml', 'html', 'css', 'sql', 'toml', 'csv',
];

function CreateFileDialog({ format, parentId }: { format: CreateFileFormat; parentId?: string }) {
  const { currentFolder, rootId, refreshDirectory, items, setItems, setModal, addLog, openItem } =
    useWorkspace();
  const option = createFileOption(format);
  const isText = format === 'text';
  const [name, setName] = useState('');
  const [extension, setExtension] = useState('txt');
  const [busy, setBusy] = useState(false);
  const parent = parentId ?? currentFolder?.id ?? rootId ?? '';
  const trimmedName = name.trim();
  const cleanExtension = extension.trim().replace(/^\.+/, '').toLowerCase();
  const extensionInvalid = isText && (!cleanExtension || /[\\/\s]/.test(cleanExtension));
  const nameInvalid =
    Boolean(trimmedName) && (/[\\/]/.test(trimmedName) || ['.', '..'].includes(trimmedName));
  let finalName = '';
  if (trimmedName && !nameInvalid) {
    if (isText) {
      if (!extensionInvalid) {
        const base = trimmedName.replace(/\.+$/, '');
        finalName = base.toLowerCase().endsWith(`.${cleanExtension}`)
          ? base
          : `${base}.${cleanExtension}`;
      }
    } else {
      const base = trimmedName.replace(/\.+$/, '');
      finalName = base.toLowerCase().endsWith(`.${format}`) ? base : `${base}.${format}`;
    }
  }
  const duplicate =
    Boolean(finalName) &&
    items.some(
      (item) =>
        !item.trash && item.parent === parent && item.name.toLowerCase() === finalName.toLowerCase(),
    );
  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy || !finalName || nameInvalid || extensionInvalid || duplicate || !parent) return;
    setBusy(true);
    try {
      const created = await createFile({ parent_id: parent, name: finalName, format });
      const entry = fileItemToItem(created, parent);
      setItems((prev) => [entry, ...prev]);
      refreshDirectory();
      addLog(`Created ${entry.name}`, entry.id);
      toast.success('File created', { action: { label: 'Open', onClick: () => openItem(entry) } });
      setModal(null);
    } catch (error) {
      setBusy(false);
      toast.error(fileApiError(error, 'Could not create the file. Please try again.'));
    }
  }
  return (
    <FormDialog
      title={`New ${option.label.toLowerCase()}`}
      description={
        isText
          ? 'Choose a file name and extension for the new text file.'
          : 'Choose a name for the new document.'
      }
      submit={busy ? 'Creating...' : 'Create file'}
      onSubmit={save}
      disabled={busy || !parent || nameInvalid || extensionInvalid || duplicate}
    >
      {isText ? (
        <div className="grid grid-cols-[minmax(0,1fr)_128px] gap-3 max-[380px]:grid-cols-1">
          <div className="field">
            <Label htmlFor="new-file-name">File name</Label>
            <Input
              id="new-file-name"
              placeholder="untitled"
              value={name}
              maxLength={200}
              onChange={(event) => setName(event.target.value)}
              onFocus={(event) => event.target.select()}
              autoFocus
              required
            />
          </div>
          <div className="field">
            <Label htmlFor="new-file-extension">Extension</Label>
            <div className="relative">
              <Input
                id="new-file-extension"
                placeholder="txt, md, go, rs"
                className="pr-9"
                value={extension}
                maxLength={20}
                onChange={(event) => setExtension(event.target.value)}
                required
              />
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <button
                    type="button"
                    aria-label="Choose extension"
                    className="absolute top-1/2 right-1 grid size-7 -translate-y-1/2 place-items-center rounded-sm text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                  >
                    <ChevronDown size={15} />
                  </button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="max-h-64 overflow-y-auto">
                  {textExtensionSuggestions.map((value) => (
                    <DropdownMenuItem
                      key={value}
                      onSelect={() => setExtension(value)}
                      className={cn(extension.replace(/^\.+/, '').toLowerCase() === value && 'bg-accent')}
                    >
                      {value}
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
        </div>
      ) : (
        <div className="field">
          <Label htmlFor="new-file-name">File name</Label>
          <Input
            id="new-file-name"
            placeholder="Untitled"
            value={name}
            maxLength={200}
            onChange={(event) => setName(event.target.value)}
            onFocus={(event) => event.target.select()}
            autoFocus
            required
          />
        </div>
      )}
      {finalName && (
        <p className="text-[13px] text-muted-foreground">
          Will be created as <span className="font-medium text-foreground">{finalName}</span>
        </p>
      )}
      {(nameInvalid || extensionInvalid || duplicate) && (
        <p className="text-xs text-destructive">
          {duplicate
            ? 'This name is already taken in this folder.'
            : extensionInvalid
              ? 'Enter a valid extension without spaces or slashes.'
              : 'Use a name without slashes or path symbols.'}
        </p>
      )}
    </FormDialog>
  );
}

function PinFolders() {
  const { active, setModal, toggle } = useWorkspace();
  const folders = active.filter((i) => i.color);
  const [pinned, setPinned] = useState(folders.filter((i) => i.pinned).map((i) => i.id));
  return (
    <FormDialog
      title="Pinned folders"
      description="Choose which folders appear in your sidebar."
      submit="Save changes"
      onSubmit={(event) => {
        event.preventDefault();
        for (const folder of folders) {
          const shouldPin = pinned.includes(folder.id);
          if (Boolean(folder.pinned) !== shouldPin) toggle(folder, 'pinned', true);
        }
        setModal(null);
        toast.success('Pinned folders updated');
      }}
    >
      <div className="max-h-[45dvh] space-y-1 overflow-auto">
        {folders.map((folder) => (
          <label
            key={folder.id}
            className="flex cursor-pointer items-center gap-3 rounded-md p-2.5 font-medium hover:bg-muted"
          >
            <MiniFolder color={folder.color!} />
            <span className="min-w-0 flex-1 truncate">{folder.name}</span>
            <Checkbox
              aria-label={folder.name}
              checked={pinned.includes(folder.id)}
              onCheckedChange={(checked) =>
                setPinned(checked ? [...pinned, folder.id] : pinned.filter((id) => id !== folder.id))
              }
            />
          </label>
        ))}
        {!folders.length && <p className="text-muted-foreground">Create a folder to pin it here.</p>}
      </div>
    </FormDialog>
  );
}

function MoveItems({ ids }: { ids: string[] }) {
  const { active, rootId, setItems, setModal, addLog } = useWorkspace();
  const rootParent = rootId ?? '';
  const picked = active.filter((i) => ids.includes(i.id));
  const moving = nestedItems(ids, active);
  const destinations = active.filter((i) => i.color && !moving.includes(i));
  const [dest, setDest] = useState(picked[0]?.parent ?? rootParent);
  const target = dest && dest !== rootParent ? destinations.find((i) => i.id === dest)?.name : 'My files';
  function move(event: FormEvent) {
    event.preventDefault();
    const all = [...active];
    const moved = picked
      .filter((i) => i.parent !== dest && !ancestors(i, active).some((p) => ids.includes(p.id)))
      .map((i) => {
        const entry = { ...i, name: uniqueName(i.name, dest, all), parent: dest, modified: Date.now() };
        all.push(entry);
        return entry;
      });
    setItems((list) => list.map((i) => moved.find((file) => i.id === file.id) ?? i));
    const message = `Moved ${picked.length === 1 ? picked[0].name : `${moved.length} items`} to ${target}`;
    addLog(message);
    toast.success(message);
    setModal(null);
  }
  return (
    <FormDialog
      title="Move to"
      description={picked.length === 1 ? picked[0].name : `${picked.length} items selected`}
      onSubmit={move}
      disabled={picked.every((i) => i.parent === dest)}
      submit="Move here"
    >
      <div className="max-h-[45dvh] overflow-auto">
        {[undefined, ...destinations].map((folder) => {
          const id = folder?.id ?? rootParent;
          const path =
            folder &&
            ancestors(folder, active)
              .map((p) => p.name)
              .join(' / ');
          return (
            <button
              key={id}
              type="button"
              className={cn(
                'flex w-full items-center gap-3 rounded-md p-3 text-left hover:bg-muted',
                id === dest && 'bg-brand-light text-brand-text',
              )}
              onClick={() => setDest(id)}
            >
              {folder ? <MiniFolder color={folder.color!} /> : <Folder size={19} />}
              <span className="min-w-0 flex-1 truncate font-medium">
                {folder?.name ?? 'My files'}
                {path && <span className="block text-xs text-muted-foreground">{path}</span>}
              </span>
              {id === dest && <Check size={17} />}
            </button>
          );
        })}
      </div>
    </FormDialog>
  );
}

function Share({ item }: { item: Item }) {
  const { setModal, currentUser, members, addLog } = useWorkspace();
  const [data, setData] = useState<ResponseNodeShares | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<'viewer' | 'editor'>('viewer');
  const [busy, setBusy] = useState<string | null>(null);
  const [links, setLinks] = useState<ShareLink[]>([]);
  const [linksLoading, setLinksLoading] = useState(true);
  const [linksError, setLinksError] = useState<string | null>(null);
  const [linkMode, setLinkMode] = useState<'permitted' | 'everyone'>('permitted');
  const [linkTTL, setLinkTTL] = useState('604800');
  const [creatingLink, setCreatingLink] = useState(false);
  const [deletingLink, setDeletingLink] = useState<string | null>(null);
  const [createdLink, setCreatedLink] = useState<ShareLink | null>(null);
  const owner = members.find((p) => p.id === item.owner) ?? currentUser;
  const shares = data?.shares ?? [];
  const roleOptions = [
    { label: 'Viewer', value: 'viewer' },
    { label: 'Editor', value: 'editor' },
  ];

  async function load() {
    setLoadError(null);
    try {
      setData(await getNodeShares(item.id));
    } catch (error) {
      setLoadError(fileApiError(error, 'Could not load sharing settings.'));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    setLoading(true);
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [item.id]);

  async function loadLinks() {
    setLinksError(null);
    try {
      setLinks(await listNodeShareLinks(item.id));
    } catch (error) {
      setLinksError(fileApiError(error, 'Could not load share links.'));
    } finally {
      setLinksLoading(false);
    }
  }

  useEffect(() => {
    setLinksLoading(true);
    void loadLinks();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [item.id]);

  async function createLink() {
    if (creatingLink) return;
    setCreatingLink(true);
    try {
      const link = await createNodeShareLink(item.id, linkMode, Number(linkTTL));
      setCreatedLink(link);
      setLinks((current) => [link, ...current]);
      addLog(`Created a ${linkMode === 'everyone' ? 'public' : 'permitted'} link for ${item.name}`, item.id);
      toast.success('Share link created');
    } catch (error) {
      toast.error(fileApiError(error, 'Could not create the share link.'));
    } finally {
      setCreatingLink(false);
    }
  }

  async function removeLink(link: ShareLink) {
    if (!link.id || deletingLink) return;
    setDeletingLink(link.id);
    try {
      await deleteNodeShareLink(item.id, link.id);
      setLinks((current) => current.filter((entry) => entry.id !== link.id));
      if (createdLink?.id === link.id) setCreatedLink(null);
      toast.success('Share link deleted');
      addLog(`Deleted a share link for ${item.name}`, item.id);
    } catch (error) {
      toast.error(fileApiError(error, 'Could not delete the share link.'));
    } finally {
      setDeletingLink(null);
    }
  }

  async function add(event: FormEvent) {
    event.preventDefault();
    const address = email.trim().toLowerCase();
    if (!address || busy) return;
    setBusy('add');
    try {
      await shareNode(item.id, address, role);
      setEmail('');
      toast.success('Access granted');
      addLog(`Shared ${item.name} with ${address}`, item.id);
      await load();
    } catch (error) {
      toast.error(fileApiError(error, 'Could not share this item. Please try again.'));
    } finally {
      setBusy(null);
    }
  }

  async function changeRole(share: NonNullable<ResponseNodeShares['shares']>[number], nextRole: string) {
    if (!share.user_id || !share.email || busy) return;
    setBusy(share.user_id);
    try {
      await shareNode(item.id, share.email, nextRole === 'editor' ? 'editor' : 'viewer');
      toast.success('Access updated');
      await load();
    } catch (error) {
      toast.error(fileApiError(error, 'Could not update access. Please try again.'));
    } finally {
      setBusy(null);
    }
  }

  async function remove(share: NonNullable<ResponseNodeShares['shares']>[number]) {
    if (!share.user_id || busy) return;
    setBusy(share.user_id);
    try {
      await removeNodeShare(item.id, share.user_id);
      toast.success('Access removed');
      addLog(`Removed ${share.email || 'a member'} from ${item.name}`, item.id);
      await load();
    } catch (error) {
      toast.error(fileApiError(error, 'Could not remove access. Please try again.'));
    } finally {
      setBusy(null);
    }
  }

  return (
    <DialogContent className="gap-5 sm:max-w-[470px]" aria-describedby={undefined}>
      <DialogHeader>
        <DialogTitle className="line-clamp-any">Share {item.name}</DialogTitle>
      </DialogHeader>
      <form onSubmit={add} className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_120px_auto]">
        <Input
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          type="email"
          placeholder="Add people by email"
          aria-label="Email address"
          required
        />
        <Choice
          label="Access role"
          value={role}
          options={roleOptions}
          onValueChange={(value) => setRole(value === 'editor' ? 'editor' : 'viewer')}
        />
        <Button disabled={!email.trim() || busy !== null}>{busy === 'add' ? 'Adding...' : 'Add'}</Button>
      </form>
      <div className="grid max-h-60 gap-3 overflow-y-auto">
        <div className="font-medium">People with access</div>
        <div className="flex items-center gap-3 text-[13px]">
          <Portrait person={owner} />
          <span className="flex-1 truncate">{owner.name || owner.email}</span>
          <span className="text-muted-foreground">Owner</span>
        </div>
        {loading && <div className="text-[13px] text-muted-foreground">Loading people with access...</div>}
        {loadError && (
          <div className="flex items-center justify-between gap-3 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] text-destructive">
            <span>{loadError}</span>
            <button type="button" className="text-btn" onClick={() => void load()}>
              Retry
            </button>
          </div>
        )}
        {!loading &&
          !loadError &&
          shares.map((share) => {
            const person = members.find((member) => member.id === share.user_id);
            return (
              <div className="flex items-center gap-3 text-[13px]" key={share.user_id || share.email}>
                {person ? (
                  <Portrait person={person} />
                ) : (
                  <span className="grid size-8 place-items-center rounded-full bg-muted">
                    <UserRound size={16} />
                  </span>
                )}
                <span className="min-w-0 flex-1">
                  <span className="block truncate">{share.name || person?.name || share.email}</span>
                  {share.email && share.name && (
                    <span className="block truncate text-xs text-muted-foreground">{share.email}</span>
                  )}
                </span>
                <Choice
                  label={`Access for ${share.email || share.name || 'member'}`}
                  className="w-[112px]"
                  value={share.role === 'editor' ? 'editor' : 'viewer'}
                  options={roleOptions}
                  onValueChange={(value) => void changeRole(share, value)}
                  disabled={busy !== null}
                />
                <button
                  type="button"
                  className="icon-btn size-6"
                  aria-label={`Remove ${share.email || share.name || 'member'}`}
                  disabled={busy !== null}
                  onClick={() => void remove(share)}
                >
                  <X size={15} />
                </button>
              </div>
            );
          })}
        {!loading && !loadError && !shares.length && (
          <div className="text-[13px] text-muted-foreground">Only you have access right now.</div>
        )}
      </div>
      <div className="grid gap-3 border-t pt-5">
        <Label className="flex items-center gap-2">
          <Link size={16} />
          Share by URL
        </Label>
        <p className="text-[13px] text-muted-foreground">
          Create a link with its own access mode and expiration. Links can be deleted at any time.
        </p>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="field gap-1.5">
            <Label>Link access</Label>
            <Choice
              label="Link access"
              value={linkMode}
              options={[
                { value: 'permitted', label: 'Permitted members' },
                { value: 'everyone', label: 'Everyone with link' },
              ]}
              onValueChange={(value) => setLinkMode(value === 'everyone' ? 'everyone' : 'permitted')}
            />
          </div>
          <div className="field gap-1.5">
            <Label>Expiration</Label>
            <Choice
              label="Link expiration"
              value={linkTTL}
              options={[
                { value: '3600', label: '1 hour' },
                { value: '86400', label: '24 hours' },
                { value: '604800', label: '7 days' },
                { value: '2592000', label: '30 days' },
                { value: '0', label: 'Never expires' },
              ]}
              onValueChange={setLinkTTL}
            />
          </div>
        </div>
        <p className="flex items-start gap-2 rounded-md border bg-muted/40 px-3 py-2 text-[13px] leading-5 text-muted-foreground">
          {linkMode === 'everyone' ? (
            <>
              <Globe2 size={16} className="mt-0.5 shrink-0" />
              Anyone with this link can view and download the shared item without signing in. Access is read-only.
            </>
          ) : (
            <>
              <UsersRound size={16} className="mt-0.5 shrink-0" />
              Only people listed above can open this link after signing in.
            </>
          )}
        </p>
        <Button type="button" variant="outline" disabled={creatingLink} onClick={() => void createLink()}>
          <Link />
          {creatingLink ? 'Creating...' : 'Create link'}
        </Button>
        {createdLink?.url && (
          <div className="field gap-2 rounded-md border border-primary/25 bg-brand-light/60 p-3">
            <Label htmlFor="created-share-link">New link ? copy it now</Label>
            <div className="flex items-center gap-2">
              <Input id="created-share-link" readOnly value={createdLink.url} className="font-mono text-xs" />
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label="Copy share link"
                onClick={() => copyText(createdLink.url ?? '', 'Share link copied')}
              >
                <Check size={16} />
              </Button>
            </div>
            <p className="text-[12px] text-muted-foreground">
              Only a hash is stored on the server, so copy the URL now.
            </p>
          </div>
        )}
        <div className="grid gap-2">
          <div className="text-[13px] font-medium">Created links</div>
          {linksLoading && <div className="text-[13px] text-muted-foreground">Loading share links...</div>}
          {linksError && (
            <div className="flex items-center justify-between gap-3 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] text-destructive">
              <span>{linksError}</span>
              <button type="button" className="text-btn" onClick={() => void loadLinks()}>
                Retry
              </button>
            </div>
          )}
          {!linksLoading &&
            !linksError &&
            links.map((link) => {
              const expired = link.status === 'expired';
              const expiryLabel = !link.expires_at
                ? 'Never expires'
                : expired
                  ? 'Expired'
                  : `Expires ${new Date(link.expires_at).toLocaleString()}`;
              return (
                <div
                  key={link.id}
                  className="flex items-center gap-2.5 rounded-md border px-3 py-2.5 text-[13px]"
                >
                  {link.mode === 'everyone' ? (
                    <Globe2 size={16} className="shrink-0 text-brand-text" />
                  ) : (
                    <UsersRound size={16} className="shrink-0 text-brand-text" />
                  )}
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium">
                      {link.mode === 'everyone' ? 'Everyone with link' : 'Permitted members'}
                    </div>
                    <div className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
                      <Clock3 size={12} />
                      <span>{expiryLabel}</span>
                    </div>
                  </div>
                  <button
                    type="button"
                    className="icon-btn size-8 text-muted-foreground hover:text-destructive"
                    aria-label={`Delete ${link.mode === 'everyone' ? 'public' : 'permitted'} share link`}
                    disabled={deletingLink === link.id}
                    onClick={() => void removeLink(link)}
                  >
                    <Trash2 size={16} />
                  </button>
                </div>
              );
            })}
          {!linksLoading && !linksError && !links.length && (
            <div className="text-[13px] text-muted-foreground">No share links created yet.</div>
          )}
        </div>
      </div>
      <div className="flex justify-end">
        <Button type="button" onClick={() => setModal(null)}>
          Done
        </Button>
      </div>
    </DialogContent>
  );
}

export function DriveDialogs() {
  const { modal, items, setModal, purge } = useWorkspace();
  if (!modal) return null;
  const item = 'id' in modal ? items.find((i) => i.id === modal.id) : undefined;
  if ('id' in modal && !item) {
    return (
      <Dialog open onOpenChange={() => setModal(null)}>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>File unavailable</DialogTitle>
          <p>This preview is no longer available on this device.</p>
        </DialogContent>
      </Dialog>
    );
  }
  return (
    <Dialog
      open
      key={modal.kind}
      onOpenChange={(open) => {
        if (!open) setModal(null);
      }}
    >
      {modal.kind === 'search' && <QuickSearch />}
      {modal.kind === 'preview' && item && <FilePreview item={item} startAt={modal.timestamp} />}
      {(modal.kind === 'create' || modal.kind === 'rename') && <EditItem item={item} />}
      {modal.kind === 'create-file' && (
        <CreateFileDialog format={modal.format} parentId={modal.parentId} />
      )}
      {modal.kind === 'upload' && <Upload initial={modal.files} />}
      {modal.kind === 'share' && item && <Share item={item} />}
      {modal.kind === 'description' && item && <DescriptionDialog item={item} />}
      {modal.kind === 'ingestion' && item && <IngestionPolicyDialog item={item} />}
      {modal.kind === 'metadata' && item && <MetadataDialog item={item} />}
      {modal.kind === 'move' && <MoveItems ids={modal.ids} />}
      {modal.kind === 'pin' && <PinFolders />}
      {modal.kind === 'delete' && (
        <FormDialog
          title="Delete forever?"
          description={`This will permanently delete ${modal.ids.length === 1 ? items.find((i) => i.id === modal.ids[0])?.name : `${modal.ids.length} items`}. This cannot be undone.`}
          danger
          submit="Delete forever"
          onSubmit={(event) => {
            event.preventDefault();
            void purge(modal.ids);
          }}
        />
      )}
    </Dialog>
  );
}
