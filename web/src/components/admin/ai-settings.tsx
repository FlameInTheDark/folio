import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import { MoreHorizontal, Pencil, Plus, RefreshCw, Server, Trash2, Zap } from 'lucide-react';
import { toast } from 'sonner';
import { Choice } from '@/components/common';
import { FormDialog } from '@/components/form-dialog';
import { ConfigAlert, ConfigTitle, NumberRow, Row, ToggleRow } from '@/components/settings-layout';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  adminApiError,
  createAdminProvider,
  deleteAdminProvider,
  getAdminAIStatus,
  listAdminModels,
  listAdminProviders,
  reindexAllFiles,
  testAdminProvider,
  updateAdminProvider,
  type AdminAIStatus,
  type AdminModel,
  type AdminProvider,
} from '@/lib/admin';
import type { FullSettings, SettingsSectionProps } from '@/lib/admin-settings';
import { fileCount } from '@/lib/files';
import { cn } from '@/utils/cn';

const MIB = 1024 * 1024;
const ACTIVE_POLL_MS = 3000;
const IDLE_POLL_MS = 30000;

function StatusLine({ label, state, detail }: { label: string; state: 'good' | 'bad' | 'unknown'; detail: string }) {
  return (
    <div className="status-line">
      <span className={cn('status-dot', state)} />
      <span>{label}</span>
      <span className="line-clamp-any">{detail}</span>
    </div>
  );
}

function IndexProgress({ status }: { status: AdminAIStatus | null }) {
  const counts = status?.counts;
  const total = counts?.total ?? 0;
  const parts = [
    { key: 'indexed', label: 'ready', count: counts?.indexed ?? 0 },
    { key: 'waiting', label: 'waiting', count: (counts?.pending ?? 0) + (counts?.processing ?? 0) },
    { key: 'skipped', label: 'not indexed', count: counts?.skipped ?? 0 },
    { key: 'failed', label: 'failed', count: counts?.failed ?? 0 },
  ].filter((part) => part.count > 0);
  return (
    <div className="index-progress">
      <div role="img" aria-label={`${counts?.indexed ?? 0} of ${total} files are ready for AI search`}>
        {parts.map((part) => (
          <i key={part.key} className={part.key} style={{ flexGrow: part.count }} />
        ))}
      </div>
      <p>
        {total
          ? parts.map((part) => (
              <span key={part.key}>
                <i className={part.key} />
                {part.count.toLocaleString()} {part.label}
              </span>
            ))
          : status
            ? 'No files yet.'
            : 'Checking…'}
      </p>
    </div>
  );
}

function ServerDialog({
  server,
  inUse,
  open,
  onClose,
  onSaved,
}: {
  server: AdminProvider | null;
  inUse: boolean;
  open: boolean;
  onClose: () => void;
  onSaved: (server: AdminProvider) => void;
}) {
  const [name, setName] = useState('');
  const [address, setAddress] = useState('');
  const [key, setKey] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!open) return;
    setName(server?.name ?? '');
    setAddress(server?.base_url ?? '');
    setKey('');
    setError('');
  }, [open, server]);

  async function save(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    try {
      const input = {
        kind: server?.kind ?? 'ollama',
        name: name.trim(),
        base_url: address.trim(),
        // Left empty, the key that is already stored stays as it is.
        ...(key.trim() ? { api_key: key.trim() } : {}),
      };
      onSaved(await (server?.id ? updateAdminProvider(server.id, input) : createAdminProvider(input)));
      onClose();
    } catch (failure) {
      setError(adminApiError(failure, 'Could not save this server.'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !busy && !next && onClose()}>
      <FormDialog
        title={server ? 'Edit server' : 'Add a server'}
        description="A computer running Ollama that Folio can reach."
        submit={busy ? 'Saving…' : 'Save'}
        disabled={busy || !name.trim() || !address.trim()}
        onSubmit={save}
      >
        {error && <ConfigAlert>{error}</ConfigAlert>}
        <div className="field">
          <Label htmlFor="server-name">Name</Label>
          <Input id="server-name" value={name} maxLength={80} placeholder="Office GPU" onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="field">
          <Label htmlFor="server-address">Address</Label>
          <Input
            id="server-address"
            type="url"
            value={address}
            placeholder="http://ollama:11434"
            onChange={(e) => setAddress(e.target.value)}
          />
          {inUse && address.trim() !== (server?.base_url ?? '') && (
            <p className="text-[13px] text-muted-foreground">
              Chat keeps using the old address until the Folio backend is restarted.
            </p>
          )}
        </div>
        <div className="field">
          <Label htmlFor="server-key">API key</Label>
          <Input
            id="server-key"
            type="password"
            autoComplete="off"
            value={key}
            placeholder={server?.has_api_key ? `Ends in ${server.api_key_last4 ?? '••••'}` : 'Only if your server asks for one'}
            onChange={(e) => setKey(e.target.value)}
          />
        </div>
      </FormDialog>
    </Dialog>
  );
}

export function AISettings({ draft, update, saved }: SettingsSectionProps & { saved: FullSettings }) {
  const { ai } = draft;
  const [status, setStatus] = useState<AdminAIStatus | null>(null);
  const [servers, setServers] = useState<AdminProvider[]>([]);
  const [models, setModels] = useState<AdminModel[] | null>(null);
  const [modelsError, setModelsError] = useState('');
  const [testing, setTesting] = useState('');
  const [editing, setEditing] = useState<AdminProvider | 'new' | null>(null);
  const [removing, setRemoving] = useState<AdminProvider | null>(null);
  const [rebuilding, setRebuilding] = useState(false);
  const [busy, setBusy] = useState(false);
  const serverId = ai.provider_id || servers[0]?.id || '';
  const waiting = (status?.counts?.pending ?? 0) + (status?.counts?.processing ?? 0);

  const loadStatus = useCallback(
    () =>
      getAdminAIStatus()
        .then(setStatus)
        .catch(() => undefined),
    [],
  );
  const loadServers = useCallback(
    () =>
      listAdminProviders()
        .then(setServers)
        .catch(() => undefined),
    [],
  );

  // `saved` changes when settings are saved, which is when the state is most likely to be different.
  useEffect(() => void loadStatus(), [loadStatus, saved]);
  useEffect(() => void loadServers(), [loadServers]);
  useEffect(() => {
    const timer = window.setInterval(() => {
      if (!document.hidden) void loadStatus();
    }, waiting ? ACTIVE_POLL_MS : IDLE_POLL_MS);
    return () => window.clearInterval(timer);
  }, [loadStatus, waiting]);

  const loadModels = useCallback((id: string) => {
    if (!id) return () => undefined;
    let active = true;
    setModels(null);
    setModelsError('');
    listAdminModels(id)
      .then((items) => active && setModels(items))
      .catch((failure) => {
        if (!active) return;
        setModels([]);
        setModelsError(adminApiError(failure, 'Could not load the models on this server.'));
      });
    return () => {
      active = false;
    };
  }, []);
  useEffect(() => loadModels(serverId), [loadModels, serverId]);

  const [chatModels, searchModels] = useMemo(() => {
    const names = (list: AdminModel[], current: string) => {
      const options = list.map((model) => ({ value: model.name ?? '', label: model.name ?? '' }));
      if (current && !options.some((option) => option.value === current))
        options.push({ value: current, label: models ? `${current} (not installed)` : current });
      return options.filter((option) => option.value);
    };
    return [
      names((models ?? []).filter((model) => model.chat), ai.chat_model),
      names((models ?? []).filter((model) => model.embedding), ai.embedding_model),
    ];
  }, [models, ai.chat_model, ai.embedding_model]);
  const chosen = models?.find((model) => model.name === ai.chat_model);

  async function test(server: AdminProvider) {
    if (!server.id) return;
    setTesting(server.id);
    try {
      const result = await testAdminProvider(server.id);
      if (result.ok) toast.success(`${server.name} is reachable`);
      else toast.error(`${server.name} did not answer`, { description: result.error });
      void loadStatus();
      if (server.id === serverId) loadModels(serverId);
    } catch (failure) {
      toast.error(adminApiError(failure, 'Could not test this server.'));
    } finally {
      setTesting('');
    }
  }

  const setIngest = (patch: Partial<FullSettings['ai']['ingest']>) => update('ai', { ingest: { ...ai.ingest, ...patch } });
  const abilities = status
    ? ['Answers questions', status.chat_tools_enabled && 'uses files', status.chat_vision_enabled && 'sees images', status.chat_audio_enabled && 'hears audio']
        .filter(Boolean)
        .join(', ')
    : '';

  return (
    <section>
      <ConfigTitle title="AI" subtitle="Runs on the Ollama servers you add here." />
      <ToggleRow
        label="AI search and chat"
        hint="Members can find files by describing them and ask questions about what is in them."
        value={ai.enabled}
        change={(enabled) => update('ai', { enabled })}
      />
      {ai.enabled && (
        <>
          <div className="status-panel">
            <StatusLine
              label="Server"
              state={!status ? 'unknown' : status.provider_healthy ? 'good' : 'bad'}
              detail={!status ? 'Checking…' : status.provider_healthy ? 'Connected' : status.provider_error || 'Not reachable'}
            />
            <StatusLine
              label="Chat"
              state={!status ? 'unknown' : status.chat_available ? 'good' : 'bad'}
              detail={!status ? 'Checking…' : status.chat_available ? abilities : status.chat_reason || 'Not available'}
            />
            <StatusLine
              label="File search"
              state={!status ? 'unknown' : status.embedding_available ? 'good' : 'bad'}
              detail={!status ? 'Checking…' : status.embedding_available ? 'Working' : status.embedding_error || 'Not available'}
            />
            <IndexProgress status={status} />
            <Button type="button" variant="outline" size="sm" disabled={!status?.counts?.total} onClick={() => setRebuilding(true)}>
              <RefreshCw /> Index all files again
            </Button>
          </div>

          <h3 className="config-section-label">Servers</h3>
          {servers.map((server) => {
            const inUse = server.id === serverId;
            return (
              <div className="config-list-row" key={server.id}>
                <Server size={20} />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate font-[540]">{server.name}</span>
                    {inUse && <span className="config-tag warm">In use</span>}
                  </div>
                  <p className="truncate">{server.base_url}</p>
                </div>
                {!inUse && (
                  <Button type="button" variant="outline" size="sm" onClick={() => update('ai', { provider_id: server.id ?? '' })}>
                    Use
                  </Button>
                )}
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <button type="button" className="icon-btn" aria-label={`Actions for ${server.name}`} disabled={testing === server.id}>
                      {testing === server.id ? <RefreshCw size={16} className="animate-spin" /> : <MoreHorizontal size={18} />}
                    </button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => void test(server)}>
                      <Zap /> Test connection
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => setEditing(server)}>
                      <Pencil /> Edit
                    </DropdownMenuItem>
                    {!inUse && server.id !== saved.ai.provider_id && (
                      <DropdownMenuItem variant="destructive" onSelect={() => setRemoving(server)}>
                        <Trash2 /> Remove
                      </DropdownMenuItem>
                    )}
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            );
          })}
          <Button type="button" variant="outline" className="mt-4" onClick={() => setEditing('new')}>
            <Plus /> Add a server
          </Button>

          <h3 className="config-section-label">Models</h3>
          {modelsError && (
            <ConfigAlert>
              {modelsError}
              <Button type="button" variant="outline" size="sm" onClick={() => loadModels(serverId)}>
                Try again
              </Button>
            </ConfigAlert>
          )}
          <Row
            label="Chat"
            hint={
              chosen && !chosen.tools
                ? 'This model cannot look things up, so it only answers about a file or folder you pick first.'
                : 'Writes the answers. Larger models are better but slower.'
            }
          >
            <Choice
              label="Chat model"
              className="config-select"
              value={ai.chat_model}
              options={chatModels}
              onValueChange={(chat_model) => update('ai', { chat_model })}
              disabled={!models}
            />
          </Row>
          <Row label="File search" hint="Turns files into something that can be searched by meaning.">
            <Choice
              label="File search model"
              className="config-select"
              value={ai.embedding_model}
              options={searchModels}
              onValueChange={(embedding_model) => update('ai', { embedding_model })}
              disabled={!models}
            />
          </Row>

          <h3 className="config-section-label">What gets indexed</h3>
          <ToggleRow
            label="Index new uploads"
            hint="The starting choice when someone uploads a file. They can change it each time."
            value={ai.index_new_uploads_by_default}
            change={(index_new_uploads_by_default) => update('ai', { index_new_uploads_by_default })}
          />
          <ToggleRow
            label="Let members index changed files automatically"
            hint="Adds the option to their preferences. Otherwise they choose Reindex for each file they change."
            value={ai.reingest_on_update}
            change={(reingest_on_update) => update('ai', { reingest_on_update })}
          />
          <ToggleRow
            label="Images, audio, video and scans"
            hint="The file search model has to support them."
            value={ai.process_media}
            change={(process_media) => update('ai', { process_media })}
          />
          <ToggleRow
            label="AI descriptions"
            hint="Members can have the chat model describe a file, which makes it easier to find."
            value={ai.descriptions_enabled}
            change={(descriptions_enabled) => update('ai', { descriptions_enabled })}
          />

          <details className="advanced">
            <summary>Advanced</summary>
            <h3 className="config-section-label">Search results</h3>
            <NumberRow
              label="Lowest match"
              hint="Results that match less than this are left out. 0 keeps everything, 1 keeps only exact matches."
              value={ai.retrieval_min_score}
              min={0}
              max={1}
              step={0.01}
              change={(retrieval_min_score) => update('ai', { retrieval_min_score })}
            />
            <NumberRow
              label="Distance from the best match"
              hint="Results also have to score at least this share of the best one. Lower shows more."
              value={ai.retrieval_score_ratio}
              min={0.01}
              max={1}
              step={0.01}
              change={(retrieval_score_ratio) => update('ai', { retrieval_score_ratio })}
            />
            <h3 className="config-section-label">Reading files</h3>
            <NumberRow
              label="Embedding dimensions"
              hint="Has to match what the file search model produces."
              value={ai.embedding_dimensions}
              min={1}
              max={8192}
              change={(embedding_dimensions) => update('ai', { embedding_dimensions })}
            />
            <NumberRow
              label="Passage length"
              hint="Files are split into passages of up to this many characters."
              value={ai.ingest.chunk_size}
              min={50}
              max={200000}
              suffix="chars"
              change={(chunk_size) =>
                setIngest({ chunk_size, chunk_overlap: Math.min(ai.ingest.chunk_overlap, chunk_size - 1) })
              }
            />
            <NumberRow
              label="Passage overlap"
              hint="Characters repeated from the end of the previous passage."
              value={ai.ingest.chunk_overlap}
              min={0}
              max={ai.ingest.chunk_size - 1}
              suffix="chars"
              change={(chunk_overlap) => setIngest({ chunk_overlap })}
            />
            <NumberRow
              label="Pages per PDF"
              value={ai.ingest.pdf_pages}
              min={1}
              max={1000}
              suffix="pages"
              change={(pdf_pages) => setIngest({ pdf_pages })}
            />
            <NumberRow
              label="Frames per video"
              value={ai.ingest.video_frames}
              min={1}
              max={100}
              suffix="frames"
              change={(video_frames) => setIngest({ video_frames })}
            />
            <NumberRow
              label="Sound per video"
              value={ai.ingest.video_audio_seconds}
              min={1}
              max={3600}
              suffix="sec"
              change={(video_audio_seconds) => setIngest({ video_audio_seconds })}
            />
            <NumberRow
              label="Largest media file"
              hint="Bigger images, audio, video and PDF files are not indexed."
              value={Math.round(ai.ingest.max_media_bytes / MIB)}
              min={1}
              max={9536}
              suffix="MiB"
              change={(value) => setIngest({ max_media_bytes: value * MIB })}
            />
            <NumberRow
              label="Text read per file"
              hint="Anything after this point in a text file is ignored."
              value={Math.round(ai.ingest.max_text_bytes / 1024)}
              min={1}
              max={97656}
              suffix="KiB"
              change={(value) => setIngest({ max_text_bytes: value * 1024 })}
            />
          </details>
        </>
      )}

      <ServerDialog
        server={editing === 'new' ? null : editing}
        inUse={editing !== 'new' && editing?.id === saved.ai.provider_id}
        open={editing !== null}
        onClose={() => setEditing(null)}
        onSaved={(server) => {
          toast.success(editing === 'new' ? `${server.name} added` : `${server.name} saved`);
          void loadServers();
          void loadStatus();
          if (server.id === serverId) loadModels(serverId);
        }}
      />
      <Dialog open={Boolean(removing)} onOpenChange={(open) => !busy && !open && setRemoving(null)}>
        <FormDialog
          title={`Remove ${removing?.name ?? 'this server'}?`}
          description="Folio forgets its address and key. Nothing changes on the server itself."
          submit={busy ? 'Removing…' : 'Remove'}
          disabled={busy}
          danger
          onSubmit={async (event) => {
            event.preventDefault();
            setBusy(true);
            try {
              await deleteAdminProvider(removing?.id ?? '');
              toast.success(`${removing?.name} removed`);
              setRemoving(null);
              void loadServers();
            } catch (failure) {
              toast.error(adminApiError(failure, 'Could not remove this server.'));
            } finally {
              setBusy(false);
            }
          }}
        />
      </Dialog>
      <Dialog open={rebuilding} onOpenChange={(open) => !busy && setRebuilding(open)}>
        <FormDialog
          title="Index all files again?"
          description={`Goes through ${fileCount(status?.counts?.total ?? 0)}. It keeps the server busy, and AI search can miss files until it is done.`}
          submit={busy ? 'Starting…' : 'Start'}
          disabled={busy}
          onSubmit={async (event) => {
            event.preventDefault();
            setBusy(true);
            try {
              toast.success(`Indexing ${fileCount(await reindexAllFiles())}`);
              setRebuilding(false);
            } catch (failure) {
              toast.error(adminApiError(failure, 'Could not start indexing.'));
            } finally {
              setBusy(false);
              void loadStatus();
            }
          }}
        />
      </Dialog>
    </section>
  );
}
