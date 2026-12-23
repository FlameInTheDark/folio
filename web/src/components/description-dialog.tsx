import { useCallback, useEffect, useState } from 'react';
import { FileText, Pencil, RefreshCw, Save, Sparkles, Trash2, X } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { DialogClose, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { HelpTip } from '@/components/help-tip';
import { Markdown } from '@/components/markdown';
import { MarkdownEditor } from '@/components/markdown-editor';
import type { FileDescription } from '@/lib/api/models/file-description';
import {
  deleteAIDescription,
  editAIDescription,
  fileApiError,
  getFileDescription,
  regenerateAIDescription,
  updateUserDescription,
} from '@/lib/file-api';
import type { Item } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';

function StatusBadge({ status }: { status?: string }) {
  const label =
    status === 'pending' || status === 'processing'
      ? 'Generating...'
      : status === 'ready'
        ? 'Ready'
        : status === 'failed'
          ? 'Failed'
          : status === 'skipped'
            ? 'Skipped'
            : 'Not generated';
  const tone =
    status === 'ready'
      ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
      : status === 'failed'
        ? 'border-destructive/30 bg-destructive/10 text-destructive'
        : status === 'pending' || status === 'processing'
          ? 'border-brand-text/25 bg-brand-light/50 text-brand-text'
          : 'border-border bg-muted/50 text-muted-foreground';
  return <span className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium ${tone}`}>{label}</span>;
}

export function DescriptionDialog({ item }: { item: Item }) {
  const { admin, setModal } = useWorkspace();
  const [data, setData] = useState<FileDescription | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [editingUser, setEditingUser] = useState(false);
  const [editingAI, setEditingAI] = useState(false);
  const [userDraft, setUserDraft] = useState('');
  const [aiDraft, setAiDraft] = useState('');
  const aiFeatureEnabled = admin.ai && admin.aiDescriptions;

  const load = useCallback(async () => {
    setError(null);
    try {
      const next = await getFileDescription(item.id);
      setData(next);
      return next;
    } catch (err) {
      setError(fileApiError(err, 'Could not load the description.'));
      return null;
    } finally {
      setLoading(false);
    }
  }, [item.id]);

  useEffect(() => {
    setLoading(true);
    void load();
  }, [load]);

  const status = data?.ai_status;
  useEffect(() => {
    if (status !== 'pending' && status !== 'processing') return;
    const interval = window.setInterval(() => {
      void getFileDescription(item.id)
        .then((next) => setData(next))
        .catch(() => undefined);
    }, 2000);
    return () => window.clearInterval(interval);
  }, [item.id, status]);

  async function saveUser() {
    if (busy || !data?.can_edit) return;
    setBusy('user');
    try {
      const next = await updateUserDescription(item.id, userDraft);
      setData(next);
      setEditingUser(false);
      toast.success('Description saved');
    } catch (err) {
      toast.error(fileApiError(err, 'Could not save the description.'));
    } finally {
      setBusy(null);
    }
  }

  async function clearUser() {
    if (busy || !data?.can_edit) return;
    setBusy('user');
    try {
      const next = await updateUserDescription(item.id, '');
      setData(next);
      setUserDraft('');
      setEditingUser(false);
      toast.success('Description deleted');
    } catch (err) {
      toast.error(fileApiError(err, 'Could not delete the description.'));
    } finally {
      setBusy(null);
    }
  }

  async function saveAI() {
    if (busy || !data?.can_edit) return;
    if (!aiDraft.trim()) {
      toast.error('Enter a description or use Delete.');
      return;
    }
    setBusy('ai');
    try {
      const next = await editAIDescription(item.id, aiDraft);
      setData(next);
      setEditingAI(false);
      toast.success('AI description updated');
    } catch (err) {
      toast.error(fileApiError(err, 'Could not update the AI description.'));
    } finally {
      setBusy(null);
    }
  }

  async function removeAI() {
    if (busy || !data?.can_edit) return;
    setBusy('ai');
    try {
      const next = await deleteAIDescription(item.id);
      setData(next);
      setEditingAI(false);
      setAiDraft('');
      toast.success('AI description deleted');
    } catch (err) {
      toast.error(fileApiError(err, 'Could not delete the AI description.'));
    } finally {
      setBusy(null);
    }
  }

  async function generateAI() {
    if (busy || !data?.can_edit) return;
    setBusy('generate');
    try {
      const next = await regenerateAIDescription(item.id);
      setData(next);
      setEditingAI(false);
      toast.success('Generating AI description...');
    } catch (err) {
      toast.error(fileApiError(err, 'Could not generate the description.'));
    } finally {
      setBusy(null);
    }
  }

  const editable = Boolean(data?.can_edit);
  const aiBusy = data?.ai_status === 'pending' || data?.ai_status === 'processing';
  const hasAI = Boolean(data?.ai_description);

  return (
    <DialogContent
      showCloseButton={false}
      aria-describedby={undefined}
      className="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(820px,94vw)]"
    >
      <div className="flex items-center gap-2.5 border-b px-4 py-3.5 sm:px-5">
        <FileText size={20} className="shrink-0 text-brand-text" />
        <DialogTitle className="mr-auto min-w-0 truncate text-[16px]!">
          Description — {item.name}
        </DialogTitle>
        <DialogClose className="icon-btn" aria-label="Close description">
          <X size={19} />
        </DialogClose>
      </div>
      <div className="flex flex-col gap-5 overflow-y-auto p-5">
        {loading ? (
          <div className="py-10 text-center text-sm text-muted-foreground">Loading description...</div>
        ) : error ? (
          <div className="flex flex-col items-center gap-3 py-8 text-center">
            <p className="text-sm text-destructive">{error}</p>
            <Button variant="outline" onClick={() => void load()}>Try again</Button>
          </div>
        ) : data ? (
          <>
            <section className="grid gap-2.5 rounded-xl border p-4">
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center gap-1.5">
                  <h3 className="text-[14px] font-semibold">Your description</h3>
                  <HelpTip label="Your description">
                    Included in search and AI answers for this file. Markdown is supported.
                  </HelpTip>
                </div>
                {editable && !editingUser && (
                  <div className="flex items-center gap-1.5">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setUserDraft(data.user_description ?? '');
                        setEditingUser(true);
                      }}
                    >
                      <Pencil size={14} />
                      {data.user_description ? 'Edit' : 'Add'}
                    </Button>
                    {data.user_description && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label="Delete your description"
                        disabled={busy === 'user'}
                        onClick={() => void clearUser()}
                      >
                        <Trash2 size={15} />
                      </Button>
                    )}
                  </div>
                )}
              </div>
              {editingUser ? (
                <div className="grid gap-2.5">
                  <MarkdownEditor
                    value={userDraft}
                    onChange={setUserDraft}
                    placeholder="Describe this file for search and AI answers..."
                    autoFocus
                  />
                  {userDraft.trim() && (
                    <div className="rounded-md border bg-muted/30 p-3">
                      <Markdown text={userDraft} />
                    </div>
                  )}
                  <div className="flex justify-end gap-2">
                    <Button type="button" variant="ghost" size="sm" onClick={() => setEditingUser(false)}>
                      Cancel
                    </Button>
                    <Button type="button" size="sm" disabled={busy === 'user'} onClick={() => void saveUser()}>
                      <Save size={14} />
                      {busy === 'user' ? 'Saving...' : 'Save'}
                    </Button>
                  </div>
                </div>
              ) : data.user_description ? (
                <div className="rounded-md border bg-muted/25 p-3">
                  <Markdown text={data.user_description} />
                </div>
              ) : (
                <p className="text-[13px] text-muted-foreground">No custom description yet.</p>
              )}
            </section>

            {aiFeatureEnabled && (
              <section className="grid gap-2.5 rounded-xl border p-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-center gap-2">
                    <Sparkles size={15} className="text-brand-text" />
                    <h3 className="text-[14px] font-semibold">AI description</h3>
                    <HelpTip label="AI description">
                      Generated from the file content with the configured chat model.
                      {data.ai_model ? ` Model: ${data.ai_model}.` : ''}
                    </HelpTip>
                    <StatusBadge status={data.ai_status} />
                  </div>
                  {editable && !editingAI && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      {!hasAI && !aiBusy && (
                        <Button type="button" size="sm" disabled={busy === 'generate'} onClick={() => void generateAI()}>
                          <Sparkles size={14} />
                          {busy === 'generate' ? 'Starting...' : 'Generate'}
                        </Button>
                      )}
                      {hasAI && (
                        <>
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            onClick={() => {
                              setAiDraft(data.ai_description ?? '');
                              setEditingAI(true);
                            }}
                          >
                            <Pencil size={14} />
                            Edit
                          </Button>
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            disabled={busy === 'generate' || aiBusy}
                            onClick={() => void generateAI()}
                          >
                            <RefreshCw size={14} className={aiBusy ? 'animate-spin' : ''} />
                            {aiBusy ? 'Generating...' : 'Regenerate'}
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            aria-label="Delete AI description"
                            disabled={busy === 'ai'}
                            onClick={() => void removeAI()}
                          >
                            <Trash2 size={15} />
                          </Button>
                        </>
                      )}
                    </div>
                  )}
                </div>
                {data.ai_error && (data.ai_status === 'failed' || data.ai_status === 'skipped') && (
                  <p className="rounded-md border border-destructive/25 bg-destructive/5 px-3 py-2 text-[12px] text-destructive">
                    {data.ai_error}
                  </p>
                )}
                {editingAI ? (
                  <div className="grid gap-2.5">
                    <MarkdownEditor value={aiDraft} onChange={setAiDraft} placeholder="Edit the AI description..." autoFocus />
                    {aiDraft.trim() && (
                      <div className="rounded-md border bg-muted/30 p-3">
                        <Markdown text={aiDraft} />
                      </div>
                    )}
                    <div className="flex justify-end gap-2">
                      <Button type="button" variant="ghost" size="sm" onClick={() => setEditingAI(false)}>
                        Cancel
                      </Button>
                      <Button type="button" size="sm" disabled={busy === 'ai'} onClick={() => void saveAI()}>
                        <Save size={14} />
                        {busy === 'ai' ? 'Saving...' : 'Save'}
                      </Button>
                    </div>
                  </div>
                ) : hasAI ? (
                  <div className="rounded-md border bg-muted/25 p-3">
                    <Markdown text={data.ai_description ?? ''} />
                  </div>
                ) : aiBusy ? (
                  <div className="flex items-center gap-2 rounded-md border bg-muted/25 px-3 py-3 text-[13px] text-muted-foreground">
                    <RefreshCw size={15} className="animate-spin" />
                    Reading the file and generating a description...
                  </div>
                ) : (
                  <p className="text-[13px] text-muted-foreground">
                    {data.ai_dismissed
                      ? 'AI description was deleted. Generate it again if you want an AI summary.'
                      : 'No AI description yet. Generate one from the file content.'}
                  </p>
                )}
              </section>
            )}
            {!editable && (
              <p className="text-[12px] text-muted-foreground">Only the file owner can modify descriptions.</p>
            )}
          </>
        ) : null}
      </div>
      <div className="flex justify-end border-t px-5 py-3">
        <Button type="button" variant="outline" onClick={() => setModal(null)}>Done</Button>
      </div>
    </DialogContent>
  );
}
