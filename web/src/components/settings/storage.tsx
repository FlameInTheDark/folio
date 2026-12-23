import { useEffect, useState } from 'react';
import { Trash2 } from 'lucide-react';
import { FileMenu } from '@/components/file-menu';
import { FileIcon } from '@/components/graphics';
import { ConfigTitle, Row } from '@/components/settings-layout';
import { StorageMeter } from '@/components/shell';
import { Button } from '@/components/ui/button';
import { searchFiles } from '@/lib/file-api';
import { fileCount, fileItemToItem, humanSize, totalBytes, type Item } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';

const LARGEST = 10;

export function StorageSettings() {
  const { items, setItems, go, openItem, admin } = useWorkspace();
  const [largest, setLargest] = useState<string[] | null>(null);
  const [failed, setFailed] = useState(false);
  const trash = items.filter((item) => item.trash && item.owner === 'me' && !item.color);
  const shown = (largest ?? [])
    .map((id) => items.find((item) => item.id === id))
    .filter((item): item is Item => Boolean(item && !item.trash));

  useEffect(() => {
    let active = true;
    searchFiles({ sort: 'size', order: 'desc', limit: LARGEST })
      .then((response) => {
        if (!active) return;
        const files = (response.items ?? []).filter((file) => file.id);
        // Menus and previews look files up in the workspace, so the ones found here have to be in it.
        setItems((list) => {
          const known = new Map(list.map((item) => [item.id, item]));
          for (const file of files)
            if (!known.has(file.id!))
              known.set(
                file.id!,
                fileItemToItem(
                  {
                    id: file.id,
                    name: file.name,
                    size_bytes: file.size_bytes,
                    mime_type: file.mime_type,
                    modified_at: file.uploaded_at,
                  },
                  '',
                ),
              );
          return [...known.values()];
        });
        setLargest(files.map((file) => file.id!));
      })
      .catch(() => active && setFailed(true));
    return () => {
      active = false;
    };
  }, [setItems]);

  return (
    <section>
      <ConfigTitle title="Storage" subtitle="Files you own count, including the ones in Trash. Files shared with you do not." />
      <StorageMeter detailed />
      <Row
        label="Trash"
        hint={
          trash.length
            ? `${fileCount(trash.length)}, ${humanSize(totalBytes(trash))}. Deleted for good after ${admin.trashDays} days.`
            : `Empty. Deleted files stay here for ${admin.trashDays} days.`
        }
      >
        <Button variant="outline" disabled={!trash.length} onClick={() => go('trash')}>
          <Trash2 />
          Open Trash
        </Button>
      </Row>
      <h3 className="config-section-label">Largest files</h3>
      {shown.map((item) => (
        <div key={item.id} className="config-list-row">
          <button
            type="button"
            className="flex min-w-0 flex-1 items-center gap-3 text-left hover:text-brand-text"
            onClick={() => openItem(item)}
          >
            <FileIcon item={item} size={22} />
            <span className="min-w-0 flex-1 truncate">{item.name}</span>
            <span className="text-[13.5px] text-muted-foreground tabular-nums">{humanSize(item.size)}</span>
          </button>
          <FileMenu item={item} />
        </div>
      ))}
      {!shown.length && (
        <p className="config-section-note py-4">
          {failed ? 'Could not load your largest files.' : largest ? 'You have no files yet.' : 'Loading…'}
        </p>
      )}
    </section>
  );
}
