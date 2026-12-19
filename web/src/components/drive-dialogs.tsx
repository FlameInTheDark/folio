import { useState, type FormEvent } from 'react';
import { Check, Folder, Link, Lock, UserRound, X } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from './ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from './ui/dialog';
import { Label } from './ui/label';
import { Checkbox } from './ui/checkbox';
import { Input } from './ui/input';
import { Switch } from './ui/switch';
import { FormDialog } from './form-dialog';
import { folderIcons, MiniFolder, Portrait } from './graphics';
import { FilePreview } from './preview';
import { Upload } from './upload';
import { QuickSearch } from './quick-search';
import {
  ancestors,
  colors,
  folderItemToItem,
  makeId,
  nestedItems,
  uniqueName,
  type FolderColor,
  type FolderIcon,
  type Item,
} from '@/lib/files';
import { createFolder, fileApiError } from '@/lib/file-api';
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

function PinFolders() {
  const { active, setItems, setModal } = useWorkspace();
  const folders = active.filter((i) => i.color);
  const [pinned, setPinned] = useState(folders.filter((i) => i.pinned).map((i) => i.id));
  return (
    <FormDialog
      title="Pinned folders"
      description="Choose which folders appear in your sidebar."
      submit="Save changes"
      onSubmit={(event) => {
        event.preventDefault();
        setItems((prev) => prev.map((i) => (i.color ? { ...i, pinned: pinned.includes(i.id) } : i)));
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
  const { update, setModal, currentUser, members, addLog, admin } = useWorkspace();
  const [email, setEmail] = useState('');
  const people = item.members ?? [];
  const shareUrl = new URL(window.location.href);
  shareUrl.hash = item.color ? `/folder/${item.id}` : `/files?preview=${item.id}`;
  const owner = members.find((p) => p.id === item.owner) ?? currentUser;

  function add(event: FormEvent) {
    event.preventDefault();
    const address = email.trim().toLowerCase();
    if ([owner.email, ...people].includes(address)) {
      toast.info('This person already has access.');
      return;
    }
    update([item.id], { members: [...people, address] });
    addLog(`Added ${address} to ${item.name}`, item.id);
    setEmail('');
    toast.success('Viewer added to this demo');
  }
  return (
    <DialogContent className="gap-5 sm:max-w-[470px]" aria-describedby={undefined}>
      <DialogHeader>
        <DialogTitle className="line-clamp-any">Share {item.name}</DialogTitle>
      </DialogHeader>
      <form onSubmit={add} className="flex gap-2">
        <Input
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          type="email"
          placeholder="Add people by email"
          aria-label="Email address"
          required
        />
        <Button disabled={!email.trim()}>Add</Button>
      </form>
      <div className="grid max-h-52 gap-3 overflow-y-auto">
        <div className="font-medium">People with access</div>
        {[owner.email, ...people].map((address) => {
          const person = members.find((p) => p.email === address);
          return (
            <div className="flex items-center gap-3 text-[13px]" key={address}>
              {person ? (
                <Portrait person={person} />
              ) : (
                <span className="grid size-8 place-items-center rounded-full bg-muted">
                  <UserRound size={16} />
                </span>
              )}
              <span className="flex-1 truncate">{person?.name || address}</span>
              <span className="text-muted-foreground">{address === owner.email ? 'Owner' : 'Viewer'}</span>
              {address !== owner.email && (
                <button
                  className="icon-btn size-6"
                  aria-label={`Remove ${address}`}
                  onClick={() => update([item.id], { members: people.filter((value) => value !== address) })}
                >
                  <X size={15} />
                </button>
              )}
            </div>
          );
        })}
      </div>
      <div className="grid gap-2 border-t pt-5">
        <Label className="flex items-center gap-2">
          <Lock size={16} />
          Allow link access
          <Switch
            disabled={!admin.sharing}
            checked={!!item.link && admin.sharing}
            onCheckedChange={(link) => update([item.id], { link })}
            className="ml-auto"
          />
        </Label>
        <p className="text-[13px] text-muted-foreground">
          {!admin.sharing
            ? 'Link sharing is disabled by your admin.'
            : 'Demo only. Links work in this browser and no emails are sent.'}
        </p>
      </div>
      <div className="flex justify-between gap-2">
        <Button
          disabled={!item.link || !admin.sharing}
          variant="outline"
          onClick={() => copyText(shareUrl.toString(), 'Link copied')}
        >
          <Link />
          Copy link
        </Button>
        <Button onClick={() => setModal(null)}>Done</Button>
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
      {modal.kind === 'preview' && item && <FilePreview item={item} />}
      {(modal.kind === 'create' || modal.kind === 'rename') && <EditItem item={item} />}
      {modal.kind === 'upload' && <Upload initial={modal.files} />}
      {modal.kind === 'share' && item && <Share item={item} />}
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
