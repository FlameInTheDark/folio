import { useEffect, useState } from 'react';
import { Info, Save, Settings2, X } from 'lucide-react';
import { toast } from 'sonner';
import { Choice } from '@/components/common';
import { HelpTip } from '@/components/help-tip';
import { Button } from '@/components/ui/button';
import { DialogClose, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import type { IngestionPolicy } from '@/lib/api/models/ingestion-policy';
import { fileApiError, getIngestionPolicy, updateIngestionPolicy } from '@/lib/file-api';
import type { Item } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';

const modeOptions = [
  { value: 'inherit', label: 'Inherit from parent' },
  { value: 'auto', label: 'Automatic' },
  { value: 'manual', label: 'Manual' },
  { value: 'off', label: 'Off' },
];

const descriptionOptions = [
  { value: 'inherit', label: 'Inherit from parent' },
  { value: 'on', label: 'On' },
  { value: 'off', label: 'Off' },
];

const reingestOptions = descriptionOptions;

export function IngestionPolicyDialog({ item }: { item: Item }) {
  const { admin, setModal, addLog } = useWorkspace();
  const [policy, setPolicy] = useState<IngestionPolicy | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [mode, setMode] = useState('inherit');
  const [descriptionMode, setDescriptionMode] = useState('inherit');
  const [reingestMode, setReingestMode] = useState('inherit');
  const [applyExisting, setApplyExisting] = useState(false);
  const descriptionsAvailable = Boolean(admin.ai && admin.aiDescriptions);

  useEffect(() => {
    let active = true;
    setLoading(true);
    getIngestionPolicy(item.id)
      .then((loaded) => {
        if (!active) return;
        setPolicy(loaded);
        setMode(loaded.mode || 'inherit');
        setDescriptionMode(
          loaded.generate_descriptions === undefined || loaded.generate_descriptions === null
            ? 'inherit'
            : loaded.generate_descriptions
              ? 'on'
              : 'off',
        );
        setReingestMode(
          loaded.reingest_on_update === undefined || loaded.reingest_on_update === null
            ? 'inherit'
            : loaded.reingest_on_update
              ? 'on'
              : 'off',
        );
      })
      .catch((err) => {
        if (active) setError(fileApiError(err, 'Could not load folder ingestion settings.'));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [item.id]);

  async function save() {
    if (saving || !policy?.can_edit) return;
    setSaving(true);
    try {
      const payload: {
        mode: string;
        apply_to_existing: boolean;
        generate_descriptions?: boolean;
        reingest_on_update?: boolean;
      } = { mode, apply_to_existing: applyExisting };
      if (descriptionMode === 'on') payload.generate_descriptions = true;
      if (descriptionMode === 'off') payload.generate_descriptions = false;
      if (reingestMode === 'on') payload.reingest_on_update = true;
      if (reingestMode === 'off') payload.reingest_on_update = false;
      const next = await updateIngestionPolicy(item.id, payload);
      setPolicy(next);
      toast.success(applyExisting ? 'Folder settings saved. Reindexing existing files.' : 'Folder settings saved');
      addLog(`Updated ingestion settings for ${item.name}`, item.id);
      setModal(null);
    } catch (err) {
      toast.error(fileApiError(err, 'Could not save folder ingestion settings.'));
    } finally {
      setSaving(false);
    }
  }

  return (
    <DialogContent
      showCloseButton={false}
      aria-describedby={undefined}
      className="w-full gap-0 p-0 sm:max-w-[560px]"
    >
      <div className="flex items-center gap-2.5 border-b px-4 py-3.5 sm:px-5">
        <Settings2 size={20} className="shrink-0 text-brand-text" />
        <DialogTitle className="mr-auto min-w-0 truncate text-[16px]!">
          Ingestion settings — {item.name}
        </DialogTitle>
        <DialogClose className="icon-btn" aria-label="Close ingestion settings">
          <X size={19} />
        </DialogClose>
      </div>
      <div className="grid gap-4 p-5">
        {loading ? (
          <div className="py-8 text-center text-sm text-muted-foreground">Loading folder settings...</div>
        ) : error ? (
          <p className="rounded-md border border-destructive/25 bg-destructive/5 px-3 py-2 text-[13px] text-destructive">
            {error}
          </p>
        ) : policy ? (
          <>
            <div className="grid gap-1.5">
              <div className="flex items-center gap-1.5">
                <Label>AI indexing mode</Label>
                <HelpTip label="AI indexing mode">
                  Automatic indexes new uploads by default. Manual lets uploaders opt in or index files later. Off disables AI indexing for this folder and its subfolders.
                </HelpTip>
              </div>
              <Choice label="AI indexing mode" value={mode} options={modeOptions} onValueChange={setMode} />
            </div>
            {descriptionsAvailable ? (
              <div className="grid gap-1.5">
                <div className="flex items-center gap-1.5">
                  <Label>AI descriptions</Label>
                  <HelpTip label="AI descriptions">
                    Controls whether uploads in this folder generate an AI description automatically. Owners can always generate a description manually from a file&apos;s menu.
                  </HelpTip>
                </div>
                <Choice
                  label="AI descriptions"
                  value={descriptionMode}
                  options={descriptionOptions}
                  onValueChange={setDescriptionMode}
                />
              </div>
            ) : (
              <p className="flex items-start gap-2 rounded-md border bg-muted/40 px-3 py-2 text-[12px] leading-5 text-muted-foreground">
                <Info size={15} className="mt-0.5 shrink-0" />
                AI descriptions are disabled by the workspace administrator.
              </p>
            )}
            {admin.ai && (
              <div className="grid gap-1.5">
                <div className="flex items-center gap-1.5">
                  <Label>Reingest on update</Label>
                  <HelpTip label="Reingest on update">
                    Automatically reingest files when they are updated in this folder. Overrides the
                    member preference and requires automatic reingestion to be allowed by the workspace
                    administrator.
                  </HelpTip>
                </div>
                <Choice
                  label="Reingest on update"
                  value={reingestMode}
                  options={reingestOptions}
                  onValueChange={setReingestMode}
                />
              </div>
            )}
            <div className="grid gap-1.5">
              <div className="flex items-center gap-1.5">
                <Label htmlFor="apply-existing-ingestion">Apply to existing files in this folder</Label>
                <HelpTip label="Apply to existing files in this folder">
                  Queues AI indexing for files in this folder and its subfolders. Turning indexing off removes AI embeddings from these files.
                </HelpTip>
              </div>
              <label className="flex cursor-pointer items-center gap-2.5 rounded-md border p-3 text-[13px]">
                <input
                  id="apply-existing-ingestion"
                  type="checkbox"
                  className="size-4 accent-primary"
                  checked={applyExisting}
                  onChange={(event) => setApplyExisting(event.target.checked)}
                />
                <span className="font-medium">Reindex existing files after saving</span>
              </label>
            </div>
            {!policy.can_edit && (
              <p className="text-[12px] text-muted-foreground">Only the folder owner can change these settings.</p>
            )}
          </>
        ) : null}
      </div>
      <div className="flex justify-end gap-2 border-t px-5 py-3">
        <Button type="button" variant="outline" onClick={() => setModal(null)}>Cancel</Button>
        <Button type="button" disabled={saving || !policy?.can_edit} onClick={() => void save()}>
          <Save size={15} />
          {saving ? 'Saving...' : 'Save settings'}
        </Button>
      </div>
    </DialogContent>
  );
}
