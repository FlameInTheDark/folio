import type { Breadcrumb } from './api/models/breadcrumb';
import type { FileItem } from './api/models/file-item';
import type { FolderItem } from './api/models/folder-item';
import type { NodeDetails } from './api/models/node-details';
import type { RecentFileItem } from './api/models/recent-file-item';
import type { TrashItem } from './api/models/trash-item';

export const colors = {
  apricot: { label: 'Apricot', tab: '#ff914c', shade: '#ffb16f', light: '#ffd7b5', ink: '#6f3617' },
  violet: { label: 'Violet', tab: '#9980f8', shade: '#b9a6fc', light: '#e0d6ff', ink: '#493581' },
  sky: { label: 'Sky', tab: '#589fff', shade: '#91c4ff', light: '#cae6ff', ink: '#254f88' },
  mint: { label: 'Mint', tab: '#45c5a2', shade: '#76d9bc', light: '#bbf3db', ink: '#165f50' },
  gold: { label: 'Gold', tab: '#eeb73a', shade: '#ffd176', light: '#ffe8ae', ink: '#754c06' },
  rose: { label: 'Rose', tab: '#f482a1', shade: '#ff9fbb', light: '#ffdaea', ink: '#8f2e51' },
};

export type FolderColor = keyof typeof colors;
export type FolderIcon = 'portfolio' | 'design' | 'camera' | 'papers' | 'chart' | 'heart' | 'folder';
const folderColorKeys = Object.keys(colors) as FolderColor[];
const folderIconKeys: FolderIcon[] = ['portfolio', 'design', 'camera', 'papers', 'chart', 'heart', 'folder'];
export type FileCategory =
  | 'Folder'
  | 'Document'
  | 'PDF'
  | 'Image'
  | 'Video'
  | 'Audio'
  | 'Design'
  | 'Spreadsheet'
  | 'Presentation'
  | 'Archive'
  | 'Other';

export type AiIndexStatus = 'pending' | 'processing' | 'indexed' | 'skipped' | 'failed';
export type AiStatusLabel = 'Folder' | 'Indexed' | 'Outdated' | 'Indexing' | 'Not indexed' | 'Failed';
export type CreateFileFormat = 'text' | 'docx' | 'xlsx' | 'pptx' | 'odt' | 'ods' | 'odp';

export interface Item {
  id: string;
  name: string;
  parent: string;
  size: number;
  owner: string;
  modified: number;
  opened?: number;
  color?: FolderColor;
  icon?: FolderIcon;
  pinned?: boolean;
  starred?: boolean;
  trash?: number;
  text?: string;
  rows?: string[][];
  cover?: string;
  movie?: string;
  uploaded?: boolean;
  remote?: boolean;
  mime?: string;
  members?: string[];
  link?: boolean;
  indexStatus?: AiIndexStatus;
  indexedAt?: number;
  sharedRoot?: boolean;
  shareRole?: string;
  searchTimestamp?: number;
}

export interface ItemAccess {
  owner?: string;
  shareRole?: string;
}

export function accessFromNodeDetails(details: NodeDetails): ItemAccess {
  const role = details.role ?? 'owner';
  return {
    owner: role === 'owner' ? 'me' : details.owner_id ?? 'me',
    shareRole: role,
  };
}

export const KB = 1000;
export const MB = KB * 1000;
export const GB = MB * 1000;
export const DAY = 86400000;

export const timeZones: Record<string, string> = {
  'Pacific Time (US)': 'America/Los_Angeles',
  'Mountain Time (US)': 'America/Denver',
  'Central Time (US)': 'America/Chicago',
  'Eastern Time (US)': 'America/New_York',
  UTC: 'UTC',
  London: 'Europe/London',
  Paris: 'Europe/Paris',
  Berlin: 'Europe/Berlin',
  'New Delhi': 'Asia/Kolkata',
  Singapore: 'Asia/Singapore',
  Tokyo: 'Asia/Tokyo',
  Sydney: 'Australia/Sydney',
};

export function dateLabel(timestamp: number, zone?: string, includeTime = false) {
  return new Date(timestamp).toLocaleString('en-US', {
    timeZone: zone ? (timeZones[zone] ?? zone) : undefined,
    dateStyle: 'medium',
    timeStyle: includeTime ? 'short' : undefined,
  });
}

const categories: Record<string, FileCategory> = {
  jpg: 'Image',
  jpeg: 'Image',
  png: 'Image',
  gif: 'Image',
  svg: 'Image',
  webp: 'Image',
  avif: 'Image',
  heic: 'Image',
  mp4: 'Video',
  mov: 'Video',
  webm: 'Video',
  avi: 'Video',
  m4v: 'Video',
  wav: 'Audio',
  mp3: 'Audio',
  m4a: 'Audio',
  ogg: 'Audio',
  flac: 'Audio',
  docx: 'Document',
  doc: 'Document',
  odt: 'Document',
  txt: 'Document',
  md: 'Document',
  rtf: 'Document',
  xls: 'Spreadsheet',
  xlsx: 'Spreadsheet',
  ods: 'Spreadsheet',
  csv: 'Spreadsheet',
  numbers: 'Spreadsheet',
  pdf: 'PDF',
  ppt: 'Presentation',
  pptx: 'Presentation',
  odp: 'Presentation',
  key: 'Presentation',
  fig: 'Design',
  sketch: 'Design',
  psd: 'Design',
  ai: 'Design',
  xd: 'Design',
  zip: 'Archive',
  rar: 'Archive',
  '7z': 'Archive',
  tar: 'Archive',
  gz: 'Archive',
};

export function extension(name: string) {
  return name.includes('.') ? name.slice(name.lastIndexOf('.') + 1).toLowerCase() : '';
}

const archivePreviewExtensions = new Set(['zip', 'tar', 'rar', '7z']);

const archivePreviewMimes = new Set([
  'application/zip',
  'application/x-zip-compressed',
  'multipart/x-zip',
  'application/x-tar',
  'application/tar',
  'application/x-gtar',
  'application/x-ustar',
  'application/vnd.rar',
  'application/x-rar-compressed',
  'application/x-rar',
  'application/x-7z-compressed',
]);

export function supportsArchivePreview(name: string, mime?: string) {
  if (archivePreviewExtensions.has(extension(name))) return true;
  const normalized = (mime ?? '').split(';')[0].trim().toLowerCase();
  return archivePreviewMimes.has(normalized);
}

export function category(item: Item): FileCategory {
  if (item.color) return 'Folder';
  const fromExtension = categories[extension(item.name)];
  if (fromExtension) return fromExtension;
  const mime = item.mime?.toLowerCase() ?? '';
  if (mime === 'application/pdf') return 'PDF';
  if (mime.startsWith('image/')) return 'Image';
  if (mime.startsWith('video/')) return 'Video';
  if (mime.startsWith('audio/')) return 'Audio';
  if (mime === 'text/csv' || mime.includes('spreadsheet')) return 'Spreadsheet';
  if (mime.includes('presentation')) return 'Presentation';
  if (mime.startsWith('text/')) return 'Document';
  if (mime.includes('zip') || mime.includes('compressed') || mime.includes('tar')) return 'Archive';
  return 'Other';
}

export function humanSize(bytes: number) {
  const unit = Math.min(4, Math.max(0, Math.floor(Math.log10(bytes || 1) / 3)));
  return `${Number((bytes / 1000 ** unit).toFixed(1))} ${['B', 'KB', 'MB', 'GB', 'TB'][unit]}`;
}

export function fileCount(count: number) {
  return `${count} file${count === 1 ? '' : 's'}`;
}

export function timeAgo(timestamp: number, zone?: string) {
  const elapsed = Math.max(0, Date.now() - timestamp);
  const minutes = Math.floor(elapsed / 60000);
  if (minutes === 0) return 'Just now';
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} hour${hours === 1 ? '' : 's'} ago`;
  if (hours < 48) return 'Yesterday';
  if (hours < 168) return `${Math.floor(hours / 24)} days ago`;
  return dateLabel(timestamp, zone);
}

export function totalBytes(items: Item[]) {
  return items.reduce((total, item) => total + item.size, 0);
}

export function ancestors(item: Item, items: Item[]) {
  const result: Item[] = [];
  let parent = items.find((i) => i.id === item.parent);
  while (parent && !result.includes(parent)) {
    result.unshift(parent);
    const id = parent.parent;
    parent = items.find((i) => i.id === id);
  }
  return result;
}

export function nestedItems(ids: string[], items: Item[]) {
  return items.filter((i) => ids.includes(i.id) || ancestors(i, items).some((p) => ids.includes(p.id)));
}

export function isDeleted(item: Item, items: Item[]) {
  return Boolean(item.trash || ancestors(item, items).some((parent) => parent.trash));
}

export function byRecent(a: Item, b: Item) {
  return (b.opened ?? b.modified) - (a.opened ?? a.modified);
}

export function normalizeIndexStatus(value?: string): AiIndexStatus | undefined {
  switch (value) {
    case 'pending':
    case 'processing':
    case 'indexed':
    case 'skipped':
    case 'failed':
      return value;
    default:
      return undefined;
  }
}

export function indexStatus(item: Item): AiStatusLabel {
  if (item.color) return 'Folder';
  switch (item.indexStatus) {
    case 'pending':
    case 'processing':
      return 'Indexing';
    case 'failed':
      return 'Failed';
    case 'indexed':
      return item.indexedAt && item.modified > item.indexedAt ? 'Outdated' : 'Indexed';
    case 'skipped':
      return item.indexedAt && item.modified > item.indexedAt ? 'Outdated' : 'Not indexed';
    default:
      return 'Not indexed';
  }
}

export function makeId() {
  return Math.random().toString(36).slice(2) + Date.now().toString(36);
}

function resolveColor(value: string | undefined, fallback: FolderColor): FolderColor {
  const key = value?.toLowerCase() as FolderColor;
  return key && folderColorKeys.includes(key) ? key : fallback;
}

function resolveIcon(value: string | undefined, fallback: FolderIcon): FolderIcon {
  const key = value?.toLowerCase() as FolderIcon;
  return key && folderIconKeys.includes(key) ? key : fallback;
}

function modifiedTime(value?: string): number {
  const parsed = value ? Date.parse(value) : NaN;
  return Number.isFinite(parsed) ? parsed : Date.now();
}

function optionalTime(value?: string): number | undefined {
  if (!value) return undefined;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

export function fileItemToItem(file: FileItem, parent: string, previous?: Item, access?: ItemAccess): Item {
  const status = file.index_status
    ? normalizeIndexStatus(file.index_status)
    : previous?.indexStatus;
  return {
    ...(previous ?? {}),
    id: file.id ?? previous?.id ?? makeId(),
    name: file.name ?? previous?.name ?? 'Untitled',
    parent,
    size: file.size_bytes ?? previous?.size ?? 0,
    owner: access?.owner ?? previous?.owner ?? 'me',
    shareRole: access?.shareRole ?? previous?.shareRole,
    modified: modifiedTime(file.modified_at),
    color: undefined,
    icon: undefined,
    remote: true,
    uploaded: false,
    trash: undefined,
    indexStatus: status,
    indexedAt: optionalTime(file.indexed_at),
    mime: file.mime_type || previous?.mime,
  };
}

export function recentFileItemToItem(file: RecentFileItem, parent: string, previous?: Item): Item {
  const item = fileItemToItem(file, parent, previous);
  const opened = file.opened_at ? Date.parse(file.opened_at) : NaN;
  if (Number.isFinite(opened)) item.opened = opened;
  return item;
}

export function folderItemToItem(folder: FolderItem, parent: string, previous?: Item, access?: ItemAccess): Item {
  return {
    ...(previous ?? {}),
    id: folder.id ?? previous?.id ?? makeId(),
    name: folder.name ?? previous?.name ?? 'Untitled folder',
    parent,
    size: 0,
    owner: access?.owner ?? previous?.owner ?? 'me',
    shareRole: access?.shareRole ?? previous?.shareRole,
    modified: modifiedTime(folder.modified_at),
    color: resolveColor(folder.color, previous?.color ?? 'apricot'),
    icon: resolveIcon(folder.icon, previous?.icon ?? 'folder'),
    remote: true,
    uploaded: false,
    trash: undefined,
    indexStatus: undefined,
    mime: undefined,
  };
}

export function nodeDetailsToItem(details: NodeDetails, parent: string, previous?: Item): Item {
  const kind = details.kind ?? '';
  const container = kind === 'folder' || kind === 'root';
  const access = accessFromNodeDetails(details);
  return {
    ...(previous ?? {}),
    id: details.id ?? previous?.id ?? makeId(),
    name: details.name ?? previous?.name ?? 'Untitled',
    parent,
    size: container ? 0 : details.size_bytes ?? previous?.size ?? 0,
    owner: access.owner ?? previous?.owner ?? 'me',
    shareRole: access.shareRole ?? previous?.shareRole,
    modified: modifiedTime(details.modified_at),
    color: container ? resolveColor(details.color ?? undefined, previous?.color ?? 'apricot') : undefined,
    icon: container ? resolveIcon(details.icon ?? undefined, previous?.icon ?? 'folder') : undefined,
    remote: true,
    uploaded: false,
    trash: undefined,
    indexStatus: container ? undefined : details.index_status ? normalizeIndexStatus(details.index_status) : previous?.indexStatus,
    indexedAt: container ? undefined : optionalTime(details.indexed_at),
    mime: container ? undefined : details.mime_type || previous?.mime,
    sharedRoot: previous?.sharedRoot,
  };
}

export function breadcrumbToFolder(crumb: Breadcrumb, parent: string, previous?: Item, access?: ItemAccess): Item {
  return {
    ...(previous ?? {}),
    id: crumb.id ?? previous?.id ?? makeId(),
    name: crumb.name ?? previous?.name ?? 'Untitled folder',
    parent,
    size: 0,
    owner: access?.owner ?? previous?.owner ?? 'me',
    shareRole: access?.shareRole ?? previous?.shareRole,
    modified: previous?.modified ?? Date.now(),
    color: previous?.color ?? 'apricot',
    icon: previous?.icon ?? 'folder',
    remote: true,
    trash: undefined,
    indexStatus: undefined,
  };
}

export function trashItemToItem(item: TrashItem): Item {
  const deleted = item.deleted_at ? Date.parse(item.deleted_at) : NaN;
  const trash = Number.isFinite(deleted) ? deleted : Date.now();
  if (item.kind === 'folder') {
    return {
      ...folderItemToItem(
        {
          id: item.id,
          name: item.name,
          has_acl: item.has_acl,
          icon: item.icon,
          color: item.color,
          modified_at: item.modified_at,
        },
        '',
      ),
      trash,
    };
  }
  return {
    ...fileItemToItem(
      {
        id: item.id,
        name: item.name,
        size_bytes: item.size_bytes,
        mime_type: item.mime_type,
        modified_at: item.modified_at,
        has_acl: item.has_acl,
      },
      '',
    ),
    trash,
  };
}

export function uniqueName(name: string, parent: string, items: Item[]) {
  let result = name;
  let count = 1;
  const dot = name.lastIndexOf('.');
  while (items.some((i) => !i.trash && i.parent === parent && i.name.toLowerCase() === result.toLowerCase())) {
    const suffix = ` (${count++})`;
    result = dot > 0 ? name.slice(0, dot) + suffix + name.slice(dot) : name + suffix;
  }
  return result;
}
