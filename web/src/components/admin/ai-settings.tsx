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

const PROVIDER_KINDS = [
  { value: 'ollama', label: 'Ollama' },
  { value: 'openrouter', label: 'OpenRouter' },
  { value: 'openai-compatible', label: 'OpenAI-compatible API' },
];
const DEFAULT_BASE_URL: Record<string, string> = {
  openrouter: 'https://openrouter.ai/api/v1',
  'openai-compatible': 'https://api.openai.com/v1',
};
const PROVIDER_KIND_LABEL: Record<string, string> = Object.fromEntries(
  PROVIDER_KINDS.map((item) => [item.value, item.label]),
);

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
  const [kind, setKind] = useState('ollama');
  const [name, setName] = useState('');
  const [address, setAddress] = useState('');
  const [key, setKey] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!open) return;
    setKind(server?.kind ?? 'ollama');
    setName(server?.name ?? '');
    setAddress(server?.base_url ?? '');
    setKey('');
    setError('');
  }, [open, server]);
  const needsAddress = kind !== 'openrouter';
  const needsKey = kind === 'openrouter' && !server?.has_api_key;

  async function save(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    try {
      const input = {
        kind,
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
        title={server ? 'Edit provider' : 'Add a provider'}
        description={
          kind === 'ollama'
            ? 'A computer running Ollama that Folio can reach.'
            : kind === 'openrouter'
              ? 'Connect to OpenRouter using an API key.'
              : 'Connect to any provider that implements the OpenAI API.'
        }
        submit={busy ? 'Saving…' : 'Save'}
        disabled={busy || !name.trim() || (needsAddress && !address.trim()) || (needsKey && !key.trim())}
        onSubmit={save}
      >
        {error && <ConfigAlert>{error}</ConfigAlert>}
        <div className="field">
          <Label htmlFor="server-kind">Type</Label>
          <Choice
            label="Provider type"
            className="w-full"
            value={kind}
            options={PROVIDER_KINDS}
            disabled={Boolean(server?.id) || busy}
            onValueChange={(next) => {
              setKind(next);
              if (!server?.id && (!address.trim() || address.trim() === DEFAULT_BASE_URL[kind])) {
                setAddress(DEFAULT_BASE_URL[next] ?? '');
                if (!name.trim() || name.trim() === PROVIDER_KIND_LABEL[kind]) {
                  setName(PROVIDER_KIND_LABEL[next] ?? '');
                }
              }
            }}
          />
        </div>
        <div className="field">
          <Label htmlFor="server-name">Name</Label>
          <Input
            id="server-name"
            value={name}
            maxLength={80}
            placeholder={kind === 'ollama' ? 'Office GPU' : kind === 'openrouter' ? 'OpenRouter' : 'My API provider'}
            onChange={(e) => setName(e.target.value)}
          />
        </div>
        <div className="field">
          <Label htmlFor="server-address">{kind === 'ollama' ? 'Address' : 'Base URL'}</Label>
          <Input
            id="server-address"
            type="url"
            value={address}
            placeholder={
              kind === 'ollama'
                ? 'http://ollama:11434'
                : kind === 'openrouter'
                  ? 'https://openrouter.ai/api/v1'
                  : 'https://api.openai.com/v1'
            }
            onChange={(e) => setAddress(e.target.value)}
          />
          {inUse && kind === 'ollama' && address.trim() !== (server?.base_url ?? '') && (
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
  const [chatModelList, setChatModelList] = useState<AdminModel[] | null>(null);
  const [chatModelsError, setChatModelsError] = useState('');
  const [searchModelList, setSearchModelList] = useState<AdminModel[] | null>(null);
  const [searchModelsError, setSearchModelsError] = useState('');
  const [testing, setTesting] = useState('');
  const [editing, setEditing] = useState<AdminProvider | 'new' | null>(null);
  const [removing, setRemoving] = useState<AdminProvider | null>(null);
  const [rebuilding, setRebuilding] = useState(false);
  const [busy, setBusy] = useState(false);
  const serverId = ai.provider_id || servers[0]?.id || '';
  const embeddingServerId =
    ai.embedding_provider_id && ai.embedding_provider_id !== '0' ? ai.embedding_provider_id : serverId;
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

  const loadChatModels = useCallback((id: string) => {
    if (!id) {
      setChatModelList([]);
      return () => undefined;
    }
    let active = true;
    setChatModelList(null);
    setChatModelsError('');
    listAdminModels(id)
      .then((items) => active && setChatModelList(items))
      .catch((failure) => {
        if (!active) return;
        setChatModelList([]);
        setChatModelsError(adminApiError(failure, 'Could not load the chat models from this provider.'));
      });
    return () => {
      active = false;
    };
  }, []);
  const loadSearchModels = useCallback((id: string) => {
    if (!id) {
      setSearchModelList([]);
      return () => undefined;
    }
    let active = true;
    setSearchModelList(null);
    setSearchModelsError('');
    listAdminModels(id)
      .then((items) => active && setSearchModelList(items))
      .catch((failure) => {
        if (!active) return;
        setSearchModelList([]);
        setSearchModelsError(adminApiError(failure, 'Could not load the file search models from this provider.'));
      });
    return () => {
      active = false;
    };
  }, []);
  useEffect(() => loadChatModels(serverId), [loadChatModels, serverId]);
  useEffect(() => loadSearchModels(embeddingServerId), [loadSearchModels, embeddingServerId]);

  const [chatModels, searchModels] = useMemo(() => {
    const names = (list: AdminModel[] | null, current: string, filter: (model: AdminModel) => boolean) => {
      const options = (list ?? [])
        .filter(filter)
        .map((model) => ({ value: model.name ?? '', label: model.name ?? '' }))
        .filter((option) => option.value);
      if (current && !options.some((option) => option.value === current))
        options.push({ value: current, label: list ? `${current} (not available)` : current });
      return options;
    };
    return [
      names(chatModelList, ai.chat_model, (model) => Boolean(model.chat)),
      names(searchModelList, ai.embedding_model, (model) => Boolean(model.embedding)),
    ];
  }, [chatModelList, searchModelList, ai.chat_model, ai.embedding_model]);
  const chosen = chatModelList?.find((model) => model.name === ai.chat_model);

  async function test(server: AdminProvider) {
    if (!server.id) return;
    setTesting(server.id);
    try {
      const result = await testAdminProvider(server.id);
      if (result.ok) toast.success(`${server.name} is reachable`);
      else toast.error(`${server.name} did not answer`, { description: result.error });
      void loadStatus();
      if (server.id === serverId) loadChatModels(serverId);
      if (server.id === embeddingServerId) loadSearchModels(embeddingServerId);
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
      <ConfigTitle title="AI" subtitle="Connect Ollama, OpenRouter, or any OpenAI-compatible API provider." />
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

          <h3 className="config-section-label">Providers</h3>
          {servers.map((server) => {
            const chatInUse = server.id === serverId;
            const searchInUse = server.id === embeddingServerId;
            return (
              <div className="config-list-row" key={server.id}>
                <Server size={20} />
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate font-[540]">{server.name}</span>
                    <span className="config-tag">{PROVIDER_KIND_LABEL[server.kind ?? 'ollama'] ?? server.kind}</span>
                    {chatInUse && <span className="config-tag warm">Chat</span>}
                    {searchInUse && <span className="config-tag warm">File search</span>}
                  </div>
                  <p className="truncate">{server.base_url}</p>
                </div>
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
                    {server.id !== saved.ai.provider_id && server.id !== saved.ai.embedding_provider_id && (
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
            <Plus /> Add a provider
          </Button>

          <h3 className="config-section-label">Models</h3>
          {chatModelsError && (
            <ConfigAlert>
              {chatModelsError}
              <Button type="button" variant="outline" size="sm" onClick={() => loadChatModels(serverId)}>
                Try again
              </Button>
            </ConfigAlert>
          )}
          {searchModelsError && embeddingServerId !== serverId && (
            <ConfigAlert>
              {searchModelsError}
              <Button type="button" variant="outline" size="sm" onClick={() => loadSearchModels(embeddingServerId)}>
                Try again
              </Button>
            </ConfigAlert>
          )}
          <Row label="Chat provider" hint="The provider used for chat answers and file descriptions.">
            <Choice
              label="Chat provider"
              className="config-select"
              value={serverId}
              options={servers.map((server) => ({ value: server.id ?? '', label: server.name ?? 'Provider' })).filter((option) => option.value)}
              onValueChange={(provider_id) => update('ai', { provider_id })}
              disabled={!servers.length}
            />
          </Row>
          <Row label="File search provider" hint="The provider used to create embeddings for AI file search.">
            <Choice
              label="File search provider"
              className="config-select"
              value={ai.embedding_provider_id || '0'}
              options={[
                { value: '0', label: 'Same as chat provider' },
                ...servers.map((server) => ({ value: server.id ?? '', label: server.name ?? 'Provider' })).filter((option) => option.value),
              ]}
              onValueChange={(embedding_provider_id) => update('ai', { embedding_provider_id })}
              disabled={!servers.length}
            />
          </Row>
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
              disabled={!chatModelList}
            />
          </Row>
          <Row label="File search" hint="Turns files into something that can be searched by meaning.">
            <Choice
              label="File search model"
              className="config-select"
              value={ai.embedding_model}
              options={searchModels}
              onValueChange={(embedding_model) => update('ai', { embedding_model })}
              disabled={!searchModelList}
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
        inUse={editing !== 'new' && (editing?.id === saved.ai.provider_id || editing?.id === saved.ai.embedding_provider_id)}
        open={editing !== null}
        onClose={() => setEditing(null)}
        onSaved={(server) => {
          toast.success(editing === 'new' ? `${server.name} added` : `${server.name} saved`);
          void loadServers();
          void loadStatus();
          if (server.id === serverId) loadChatModels(serverId);
          if (server.id === embeddingServerId) loadSearchModels(embeddingServerId);
        }}
      />
      <Dialog open={Boolean(removing)} onOpenChange={(open) => !busy && !open && setRemoving(null)}>
        <FormDialog
          title={`Remove ${removing?.name ?? 'this provider'}?`}
          description="Folio forgets its address and key. Nothing changes on the provider itself."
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
