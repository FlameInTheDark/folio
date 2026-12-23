import { useCallback, useEffect, useRef, useState } from 'react';
import { ArrowLeft, Download, FileText, RefreshCw, Save, ShieldAlert } from 'lucide-react';
import { toast } from 'sonner';
import { Logo } from '@/components/graphics';
import { Login } from './login';
import { MonacoTextEditor } from '@/components/monaco-editor';
import { Button } from '@/components/ui/button';
import type { WopiOpenResponse } from '@/lib/api/models/wopi-open-response';
import { normalizeIndexStatus } from '@/lib/files';
import {
  downloadFile,
  fileApiError,
  getTextFile,
  openWopi,
  saveTextFile,
} from '@/lib/file-api';
import { useWorkspace } from '@/lib/workspace';

function Splash({ label }: { label: string }) {
  return (
    <main className="grid min-h-dvh place-items-center bg-background">
      <div className="flex flex-col items-center gap-4 text-muted-foreground">
        <Logo />
        <div className="flex items-center gap-2 text-sm">
          <span className="size-4 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-foreground" />
          {label}
        </div>
      </div>
    </main>
  );
}

function errorText(error: unknown, fallback: string) {
  return fileApiError(error, fallback);
}

export function DocumentEditorPage() {
  const { section, query, authStatus, editor, items, update, refreshDirectory } = useWorkspace();
  const nodeId = section.trim();
  const mode = (query.get('mode') || 'view').toLowerCase();
  const returnPath = query.get('return') || '';
  const item = items.find((entry) => entry.id === nodeId);
  const isTextMode = mode === 'text';
  const officeMode = mode === 'edit' ? 'edit' : 'view';
  const [error, setError] = useState<string | null>(null);
  const [retry, setRetry] = useState(0);
  const [loading, setLoading] = useState(true);
  const containerRef = useRef<HTMLDivElement>(null);
  const wopiRef = useRef<WopiOpenResponse | null>(null);

  const [textContent, setTextContent] = useState('');
  const [textFilename, setTextFilename] = useState('');
  const [savedContent, setSavedContent] = useState('');
  const [textVersion, setTextVersion] = useState('');
  const [textLoading, setTextLoading] = useState(isTextMode);
  const [saving, setSaving] = useState(false);
  const dirty = isTextMode && textContent !== savedContent;

  const back = useCallback(() => {
    refreshDirectory();
    if (dirty && !window.confirm('You have unsaved changes. Leave without saving?')) return;
    window.location.hash = returnPath ? `#${returnPath.startsWith('/') ? returnPath : `/${returnPath}`}` : '#/files';
  }, [dirty, refreshDirectory, returnPath]);

  const downloadOriginal = useCallback(async () => {
    if (!nodeId) return;
    try {
      const response = await downloadFile(nodeId, false);
      if (!response.url) throw new Error('Download unavailable.');
      const link = document.createElement('a');
      link.href = response.url;
      link.target = '_blank';
      link.rel = 'noopener';
      document.body.appendChild(link);
      link.click();
      link.remove();
    } catch (err) {
      toast.error(errorText(err, 'Could not download this file.'));
    }
  }, [nodeId]);

  // Native text file editing
  useEffect(() => {
    if (!isTextMode || authStatus !== 'authenticated' || !nodeId) return;
    let cancelled = false;
    setTextLoading(true);
    setError(null);
    getTextFile(nodeId)
      .then((response) => {
        if (cancelled) return;
        const content = response.content ?? '';
        setTextContent(content);
        setTextFilename(response.name || item?.name || 'untitled.txt');
        setSavedContent(content);
        setTextVersion(response.version ?? '');
      })
      .catch((err) => {
        if (!cancelled) setError(errorText(err, 'Could not open this text file for editing.'));
      })
      .finally(() => {
        if (!cancelled) setTextLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [authStatus, isTextMode, item?.name, nodeId, retry]);

  async function saveText() {
    if (saving || !nodeId) return;
    setSaving(true);
    try {
      const response = await saveTextFile(nodeId, textContent, textVersion);
      setTextVersion(response.version ?? textVersion);
      if (response.name) setTextFilename(response.name);
      setSavedContent(textContent);
      const modified = response.modified_at ? Date.parse(response.modified_at) : NaN;
      const indexedAt = response.indexed_at ? Date.parse(response.indexed_at) : NaN;
      update([nodeId], {
        text: textContent,
        modified: Number.isFinite(modified) ? modified : Date.now(),
        indexStatus: normalizeIndexStatus(response.index_status) ?? 'skipped',
        indexedAt: Number.isFinite(indexedAt) ? indexedAt : undefined,
      });
      refreshDirectory();
      toast.success('File saved');
    } catch (err) {
      toast.error(errorText(err, 'Could not save this file.'));
    } finally {
      setSaving(false);
    }
  }

  // WOPI office document editing
  useEffect(() => {
    if (isTextMode || authStatus !== 'authenticated' || !nodeId) return;
    if (!editor.enabled) {
      setError('Office document editing is not configured.');
      setLoading(false);
      return;
    }
    let cancelled = false;
    setError(null);
    setLoading(true);
    const container = containerRef.current;
    if (!container) return;
    container.innerHTML = '';

    const handleMessage = (event: MessageEvent) => {
      const expectedOrigin = wopiRef.current?.editor_origin;
      if (!expectedOrigin || event.origin !== expectedOrigin) return;
      let payload: unknown = event.data;
      if (typeof payload === 'string') {
        try {
          payload = JSON.parse(payload);
        } catch {
          return;
        }
      }
      if (!payload || typeof payload !== 'object') return;
      const record = payload as { msgId?: string; values?: { Status?: string; Type?: string }; type?: string };
      const msgId = String(record.msgId ?? record.type ?? '');
      if (msgId === 'App_LoadingStatus') {
        const status = record.values?.Status;
        if (status === 'Document_Loaded') setLoading(false);
      } else if (msgId === 'Close' || msgId === 'UI_Close' || msgId.toLowerCase().includes('close')) {
        back();
      } else if (record.values?.Type === 'Close') {
        back();
      }
    };
    window.addEventListener('message', handleMessage);

    const iframeName = 'folio-office-editor';
    let iframe: HTMLIFrameElement | null = null;
    openWopi(nodeId, officeMode)
      .then((response) => {
        if (cancelled) return;
        if (!response.url || !response.access_token) throw new Error('The editor did not return a session.');
        wopiRef.current = response;
        iframe = document.createElement('iframe');
        iframe.name = iframeName;
        iframe.title = item?.name || 'Document editor';
        iframe.className = 'h-full w-full border-0 bg-white';
        iframe.onload = () => window.setTimeout(() => setLoading(false), 1200);
        container.appendChild(iframe);
        const form = document.createElement('form');
        form.method = 'POST';
        form.action = response.url;
        form.target = iframeName;
        form.style.display = 'none';
        for (const [name, value] of [
          ['access_token', response.access_token],
          ['access_token_ttl', String(response.access_token_ttl ?? '')],
        ]) {
          const input = document.createElement('input');
          input.type = 'hidden';
          input.name = name;
          input.value = value;
          form.appendChild(input);
        }
        document.body.appendChild(form);
        form.submit();
        form.remove();
      })
      .catch((err) => {
        if (cancelled) return;
        setError(errorText(err, 'The document editor is unavailable. Download the file to view it.'));
        setLoading(false);
      });
    return () => {
      cancelled = true;
      window.removeEventListener('message', handleMessage);
      if (iframe) iframe.remove();
      container.innerHTML = '';
      wopiRef.current = null;
    };
  }, [authStatus, back, editor.enabled, isTextMode, item?.name, nodeId, officeMode, retry]);

  if (authStatus === 'loading') return <Splash label="Checking your session..." />;
  if (authStatus !== 'authenticated') return <Login />;
  if (!nodeId) {
    return (
      <main className="grid min-h-dvh place-items-center p-6">
        <p className="text-sm text-destructive">No document was selected.</p>
      </main>
    );
  }

  const title = item?.name || (isTextMode ? 'Text editor' : 'Document editor');

  return (
    <main className="flex h-dvh flex-col bg-background">
      <header className="flex shrink-0 items-center gap-2 border-b px-3 py-2.5 sm:px-4">
        <Button variant="ghost" size="sm" onClick={back}>
          <ArrowLeft size={16} />
          Back
        </Button>
        <div className="mx-1 h-5 w-px bg-border" />
        {isTextMode ? <FileText size={18} className="text-brand-text" /> : null}
        <h1 className="min-w-0 flex-1 truncate text-[15px] font-semibold">{title}</h1>
        <span className="hidden rounded-full border px-2 py-0.5 text-[11px] text-muted-foreground sm:inline">
          {isTextMode ? (dirty ? 'Unsaved changes' : 'Text editor') : officeMode === 'edit' ? 'Editing' : 'Read only'}
        </span>
        {isTextMode ? (
          <Button size="sm" disabled={saving || !dirty} onClick={() => void saveText()}>
            <Save size={15} />
            {saving ? 'Saving...' : 'Save'}
          </Button>
        ) : (
          <Button variant="outline" size="sm" onClick={() => void downloadOriginal()}>
            <Download size={15} />
            <span className="max-sm:hidden">Download</span>
          </Button>
        )}
      </header>

      {isTextMode ? (
        <section className="min-h-0 flex-1 p-3 sm:p-5">
          {textLoading ? (
            <div className="grid h-full place-items-center text-sm text-muted-foreground">Loading file...</div>
          ) : error ? (
            <div className="grid h-full place-items-center">
              <div className="flex max-w-md flex-col items-center gap-3 text-center">
                <ShieldAlert size={30} className="text-destructive" />
                <p className="text-sm text-muted-foreground">{error}</p>
                <div className="flex gap-2">
                  <Button variant="outline" onClick={() => setRetry((value) => value + 1)}>
                    <RefreshCw size={15} />
                    Try again
                  </Button>
                  <Button onClick={() => void downloadOriginal()}>
                    <Download size={15} />
                    Download
                  </Button>
                </div>
              </div>
            </div>
          ) : (
            <MonacoTextEditor
              value={textContent}
              onChange={setTextContent}
              filename={textFilename || item?.name || 'untitled.txt'}
              onSave={() => void saveText()}
              className="mx-auto h-full min-h-[320px] max-w-6xl"
            />
          )}
        </section>
      ) : (
        <section className="relative min-h-0 flex-1 overflow-hidden bg-muted/30">
          <div ref={containerRef} className="h-full w-full" />
          {loading && !error && (
            <div className="absolute inset-0 grid place-items-center bg-background/85 backdrop-blur-sm">
              <div className="flex flex-col items-center gap-3 text-sm text-muted-foreground">
                <span className="size-5 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-foreground" />
                Opening document...
              </div>
            </div>
          )}
          {error && (
            <div className="absolute inset-0 grid place-items-center bg-background p-6">
              <div className="flex max-w-md flex-col items-center gap-3 text-center">
                <ShieldAlert size={32} className="text-destructive" />
                <h2 className="text-lg font-semibold">Editor unavailable</h2>
                <p className="text-sm text-muted-foreground">{error}</p>
                <div className="flex flex-wrap justify-center gap-2">
                  <Button variant="outline" onClick={() => setRetry((value) => value + 1)}>
                    <RefreshCw size={15} />
                    Try again
                  </Button>
                  <Button onClick={() => void downloadOriginal()}>
                    <Download size={15} />
                    Download file
                  </Button>
                </div>
              </div>
            </div>
          )}
        </section>
      )}
    </main>
  );
}
