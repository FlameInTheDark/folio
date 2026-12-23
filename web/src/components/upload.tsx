import { useEffect, useRef, useState, type FormEvent } from 'react';
import { CloudUpload, File, FileText, Sparkles, X } from 'lucide-react';
import { setMany } from 'idb-keyval';
import { toast } from 'sonner';
import { FormDialog } from './form-dialog';
import { HelpTip } from './help-tip';
import { Switch } from './ui/switch';
import {
  fileCount,
  fileItemToItem,
  humanSize,
  makeId,
  MB,
  totalBytes,
  uniqueName,
  type Item,
} from '@/lib/files';
import { fileApiError, getIngestionPolicy, uploadFile } from '@/lib/file-api';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';

export function Upload({ initial = [] }: { initial?: File[] }) {
  const {
    admin,
    currentFolder,
    items,
    setItems,
    setModal,
    capacity,
    usage,
    addLog,
    page,
    go,
    prefs,
    rootId,
    refreshDirectory,
  } = useWorkspace();
  const [files, setFiles] = useState(initial);
  const [index, setIndex] = useState(admin.autoIndex && admin.ai);
  const [generateDescription, setGenerateDescription] = useState(prefs.generateDescriptions);
  const [hover, setHover] = useState(false);
  const [busy, setBusy] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const controllerRef = useRef<AbortController | null>(null);
  const max = Number(admin.uploadSize) * MB;
  const tooBig = files.some((file) => file.size > max);
  const full = files.reduce((n, file) => n + file.size, usage) > capacity;
  const remote = Boolean(rootId);
  const parentFolder = currentFolder?.id ?? rootId ?? '';
  useEffect(() => {
    if (!remote || !parentFolder || !admin.ai) return;
    let active = true;
    getIngestionPolicy(parentFolder)
      .then((policy) => {
        if (!active) return;
        if (policy.effective_mode === 'auto') setIndex(Boolean(admin.autoIndex));
        else if (policy.effective_mode) setIndex(false);
        if (admin.aiDescriptions) {
          setGenerateDescription(
            policy.effective_generate_descriptions === undefined || policy.effective_generate_descriptions === null
              ? prefs.generateDescriptions
              : Boolean(policy.effective_generate_descriptions),
          );
        }
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [admin.ai, admin.autoIndex, admin.aiDescriptions, parentFolder, prefs.generateDescriptions, remote]);
  function addFiles(list: FileList) {
    setFiles((prev) => [...prev, ...Array.from(list)]);
  }
  useEffect(
    () => () => {
      controllerRef.current?.abort();
    },
    [],
  );
  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy || tooBig || full || !files.length) return;
    setBusy(true);
    const batch: Item[] = [];
    const parent = currentFolder?.id ?? rootId ?? '';
    const controller = new AbortController();
    controllerRef.current = controller;
    try {
      if (remote) {
        for (const file of files) {
          const name = uniqueName(file.name, parent, [...items, ...batch]);
          const uploaded = await uploadFile(
            file,
            parent,
            name,
            controller.signal,
            index,
            admin.aiDescriptions ? generateDescription : undefined,
          );
          const entry = fileItemToItem(uploaded, parent);
          batch.push(entry);
        }
        setItems((prev) => [...batch, ...prev]);
        refreshDirectory();
      } else {
        for (const file of files) {
          const name = uniqueName(file.name, parent, [...items, ...batch]);
          const entry: Item = {
            id: makeId(),
            owner: 'me',
            parent,
            uploaded: true,
            size: file.size,
            name,
            modified: Date.now(),
            opened: Date.now(),
          };
          const isText = file.type.startsWith('text/') || /\.(txt|md|csv|json|log)$/i.test(name);
          if (isText) entry.text = await file.slice(0, 20000).text();
          batch.push(entry);
        }
        await setMany(batch.map((entry, i) => [entry.id, files[i]]));
        setItems((prev) => [...batch, ...prev]);
      }
      const message = `Uploaded ${batch.length === 1 ? batch[0].name : fileCount(batch.length)}`;
      addLog(message, batch[0].id);
      if (prefs.quotaUpdates && usage + totalBytes(batch) > capacity * 0.9)
        addLog('You have used over 90% of your storage.', undefined, true);
      setModal(null);
      if (page === 'folders') go('files');
      toast.success(message, {
        action: { label: 'View', onClick: () => setModal({ kind: 'preview', id: batch[0].id }) },
      });
    } catch (error) {
      if (remote && batch.length) {
        setItems((prev) => [...batch, ...prev]);
        refreshDirectory();
        setFiles((current) => current.slice(batch.length));
      }
      if (controller.signal.aborted || (error instanceof Error && error.name === 'AbortError')) {
        setBusy(false);
        return;
      }
      setBusy(false);
      toast.error(
        remote
          ? fileApiError(error, 'Could not upload the selected files. Please try again.')
          : 'Could not store the upload. Check available space in this browser.',
      );
    } finally {
      if (controllerRef.current === controller) controllerRef.current = null;
    }
  }
  return (
    <FormDialog
      title="Upload files"
      description={
        remote
          ? `Add files to ${currentFolder?.name || 'My files'}.`
          : `Add files to ${currentFolder?.name || 'My files'} on this device.`
      }
      onSubmit={save}
      submit={busy ? 'Uploading...' : files.length ? `Upload ${fileCount(files.length)}` : 'Upload'}
      disabled={busy || !files.length || tooBig || full}
    >
      <input
        ref={picker}
        className="hidden"
        type="file"
        multiple
        aria-label="Choose files"
        onChange={(event) => {
          if (event.currentTarget.files) addFiles(event.currentTarget.files);
          event.currentTarget.value = '';
        }}
      />
      <button
        type="button"
        onClick={() => picker.current?.click()}
        onDragOver={(event) => {
          event.preventDefault();
          setHover(true);
        }}
        onDragLeave={() => setHover(false)}
        onDrop={(event) => {
          event.preventDefault();
          setHover(false);
          addFiles(event.dataTransfer.files);
        }}
        className={cn(
          'flex flex-col items-center justify-center gap-1.5 rounded-xl border-[1.5px] border-dashed px-2 py-9 hover:border-primary [&>*]:pointer-events-none',
          hover ? 'border-primary bg-brand-light' : 'border-input bg-muted/60',
        )}
      >
        <CloudUpload size={34} className="mb-2 text-primary" />
        <span className="font-medium">
          Drop files here or <span className="text-brand-text">browse</span>
        </span>
        <span className="text-xs text-muted-foreground">Up to {humanSize(max)} per file</span>
      </button>
      {files.length > 0 && (
        <div className="grid max-h-[25dvh] gap-2 overflow-y-auto">
          {files.map((file, i) => (
            <div className="flex min-w-0 items-center gap-2 text-[13px]" key={i}>
              <File size={17} className="text-muted-foreground" />
              <span className="min-w-0 flex-1 truncate">{file.name}</span>
              <span className={cn('text-xs text-muted-foreground', file.size > max && 'text-destructive')}>
                {humanSize(file.size)}
              </span>
              <button
                type="button"
                className="icon-btn size-7"
                aria-label={`Remove ${file.name}`}
                onClick={() => setFiles(files.filter((_, n) => n !== i))}
              >
                <X size={15} />
              </button>
            </div>
          ))}
        </div>
      )}
      {(tooBig || full) && (
        <p className="text-[13px] text-destructive" role="alert">
          {full ? 'Not enough storage available.' : 'Remove files above the upload limit.'}
        </p>
      )}
      {admin.ai && (
        <div className="flex items-center gap-2.5">
          <Sparkles size={17} className="text-primary" />
          <span className="text-[13px] font-medium">Index for AI Search</span>
          <HelpTip label="Index for AI Search">
            Create AI embeddings for this upload according to the destination folder&apos;s indexing mode.
          </HelpTip>
          <Switch className="ml-auto" aria-label="Index for AI Search" checked={index} onCheckedChange={setIndex} />
        </div>
      )}
      {admin.ai && admin.aiDescriptions && (
        <div className="flex items-center gap-2.5">
          <FileText size={17} className="text-primary" />
          <span className="text-[13px] font-medium">Generate AI description</span>
          <HelpTip label="Generate AI description">
            Ask the configured chat model to describe this file during ingestion. Overrides your default preference for this upload.
          </HelpTip>
          <Switch
            className="ml-auto"
            aria-label="Generate AI description"
            checked={generateDescription}
            onCheckedChange={setGenerateDescription}
          />
        </div>
      )}
    </FormDialog>
  );
}
