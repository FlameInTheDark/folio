import { useEffect, useState } from 'react';
import { get } from 'idb-keyval';
import { toast } from 'sonner';
import { downloadFile } from './file-api';
import { ancestors, category, nestedItems, type Item } from './files';

export function useStored<T>(name: string, defaults: T | (() => T)) {
  const key = `folio.v1.${name}`;
  const [state, setState] = useState<T>(() => {
    try {
      const saved = localStorage.getItem(key);
      if (saved !== null) return JSON.parse(saved) as T;
    } catch {
      /* Storage can be disabled in a private browser. */
    }
    return typeof defaults === 'function' ? (defaults as () => T)() : defaults;
  });
  useEffect(() => {
    try {
      localStorage.setItem(key, JSON.stringify(state));
    } catch {
      toast.warning('Changes are only available until you reload this page.', { id: 'storage' });
    }
  }, [key, state]);
  return [state, setState] as const;
}

export function usePreviewUrl(item: Item, full = false) {
  const [source, setSource] = useState('');
  useEffect(() => {
    setSource('');
    const type = category(item);
    if (item.remote) {
      const previewable = type === 'Image' || (full && (type === 'Video' || type === 'Audio' || type === 'PDF'));
      if (!previewable) return;
      let active = true;
      downloadFile(item.id, full)
        .then((response) => {
          if (active && response.url) setSource(response.url);
        })
        .catch(() => {
          if (active) toast.error('This preview is unavailable.');
        });
      return () => {
        active = false;
      };
    }
    if (!item.uploaded || (!full && type !== 'Image')) return;
    let url = '';
    let active = true;
    get<Blob>(item.id)
      .then((blob) => {
        if (!blob || !active) return;
        // Only expose PDF data to the embedded viewer, even for renamed uploads.
        const data = type === 'PDF' ? blob.slice(0, blob.size, 'application/pdf') : blob;
        url = URL.createObjectURL(data);
        setSource(url);
      })
      .catch(() => {
        if (active) toast.error('This local preview is unavailable.');
      });
    return () => {
      active = false;
      if (url) URL.revokeObjectURL(url);
    };
  }, [item.id, item.remote, item.uploaded, item.mime, item.name, full]);
  return (full && item.movie) || item.cover || source;
}

function saveBlob(data: Blob, name: string) {
  const url = URL.createObjectURL(data);
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}

async function exportItem(item: Item) {
  if (item.remote) {
    const response = await downloadFile(item.id, false);
    if (!response.url) throw new Error('The download link is unavailable.');
    const file = await fetch(response.url);
    if (!file.ok) throw new Error('The file could not be downloaded.');
    return { blob: await file.blob(), name: item.name };
  }
  if (item.uploaded) {
    const blob = await get<Blob>(item.id);
    if (!blob) throw new Error('This upload is not available on this device.');
    return { blob, name: item.name };
  }
  if (item.movie || item.cover) {
    const response = await fetch((item.movie || item.cover)!);
    if (!response.ok) throw new Error('The preview could not be downloaded.');
    const name = item.movie
      ? item.name.replace(/\.mp4$/i, '.webm')
      : category(item) === 'Image'
        ? item.name
        : `${item.name}.jpg`;
    return { blob: await response.blob(), name };
  }
  if (item.rows) {
    const csv = item.rows.map((row) => row.map((cell) => `"${cell.replace(/"/g, '""')}"`).join(',')).join('\r\n');
    return { blob: new Blob([csv], { type: 'text/csv' }), name: item.name.replace(/\.[^.]+$/, '') + '.csv' };
  }
  return {
    blob: new Blob([item.text || item.name], { type: 'text/plain' }),
    name: /\.(txt|csv)$/i.test(item.name) ? item.name : `${item.name}.txt`,
  };
}

export async function download(chosen: Item[], items: Item[]) {
  const sample = chosen.some((i) => !i.uploaded && !i.remote && category(i) !== 'Image' && !i.movie);
  try {
    if (chosen.length === 1 && !chosen[0].color) {
      const { blob, name } = await exportItem(chosen[0]);
      saveBlob(blob, name);
    } else {
      const { default: JSZip } = await import('jszip');
      const zip = new JSZip();
      const ids = chosen.map((item) => item.id);
      for (const item of nestedItems(ids, items)) {
        const parents = ancestors(item, items);
        const first = parents.findIndex((p) => ids.includes(p.id));
        const path =
          first < 0
            ? ''
            : parents
                .slice(first)
                .map((p) => `${p.name}/`)
                .join('');
        if (item.color) zip.folder(path + item.name);
        else {
          const { blob, name } = await exportItem(item);
          zip.file(path + name, blob);
        }
      }
      saveBlob(
        await zip.generateAsync({ type: 'blob' }),
        chosen.length === 1 ? `${chosen[0].name}.zip` : 'Folio files.zip',
      );
    }
    if (sample) toast.info('Demo files download as preview images, text or CSV.');
  } catch (error) {
    toast.error(error instanceof Error ? error.message : 'Could not download the selection.');
  }
}

export async function copyText(text: string, success = 'Copied to clipboard') {
  try {
    await navigator.clipboard.writeText(text);
    toast.success(success);
    return;
  } catch {
    // Clipboard access can be blocked; fall back to a hidden field.
  }
  try {
    const field = document.createElement('textarea');
    field.value = text;
    field.setAttribute('readonly', '');
    field.style.cssText = 'position:fixed;top:0;left:0;opacity:0';
    document.body.append(field);
    field.select();
    const copied = document.execCommand('copy');
    field.remove();
    if (!copied) throw new Error('copy rejected');
    toast.success(success);
  } catch {
    toast.error('Copying is blocked in this browser.');
  }
}
