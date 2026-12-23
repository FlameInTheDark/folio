import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  Ban,
  Copy,
  Download,
  KeyRound,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Trash2,
  UserCheck,
  UserPlus,
  UserX,
} from 'lucide-react';
import { toast } from 'sonner';
import { ConfigTitle, Row, SaveRow, SelectRow, SettingsPage, ToggleRow } from '@/components/settings-layout';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Choice, Empty } from '@/components/common';
import { Portrait } from '@/components/graphics';
import { FormDialog } from '@/components/form-dialog';
import { ActionContextMenu } from '@/components/file-menu';
import { copyText } from '@/lib/storage';
import {
  adminApiError,
  createAdminInvitation,
  getAdminAIStatus,
  getAdminSettings,
  listAdminAudit,
  listAdminInvitations,
  listAdminMembers,
  listAdminModels,
  listAdminProviders,
  reindexAllFiles,
  resendAdminInvitation,
  revokeAdminInvitation,
  revokeMemberSessions,
  testAdminProvider,
  updateAdminMember,
  updateAdminSettings,
  type AdminAIStatus,
  type AdminInvitation,
  type AdminInvitationDelivery,
  type AdminMember,
  type AdminModel,
  type AdminProvider,
  type AdminSettings,
} from '@/lib/admin';
import { dateLabel, GB, humanSize, MB, timeAgo } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';
import type { Person } from '@/lib/sample';

const sections = {
  general: 'General',
  members: 'Members',
  storage: 'Storage',
  ai: 'AI & indexing',
  security: 'Security',
  activity: 'Activity',
};

const roles = ['System admin', 'Member'];

type FullSettings = {
  workspace: { name: string; contact_email: string };
  registration: { invite_only: boolean };
  storage: {
    default_quota_bytes: number;
    max_upload_bytes: number;
    trash_retention_days: number;
    versioning: boolean;
  };
  ai: {
    enabled: boolean;
    index_new_uploads_by_default: boolean;
    reingest_on_update: boolean;
    process_media: boolean;
    descriptions_enabled: boolean;
    provider_id: string;
    chat_model: string;
    embedding_model: string;
    embedding_dimensions: number;
    ingest: {
      chunk_size: number;
      chunk_overlap: number;
      video_frames: number;
      video_audio_seconds: number;
      pdf_pages: number;
      max_media_bytes: number;
      max_text_bytes: number;
    };
    retrieval_min_score: number;
    retrieval_score_ratio: number;
  };
  security: {
    require_mfa: boolean;
    session_lifetime_hours: number;
    activity_retention_days: number;
  };
  webdav: {
    enabled: boolean;
  };
};

function normalizeSettings(raw?: AdminSettings): FullSettings {
  const ai = raw?.ai;
  const ingest = ai?.ingest;
  const storage = raw?.storage;
  return {
    workspace: {
      name: raw?.workspace?.name ?? 'My workspace',
      contact_email: raw?.workspace?.contact_email ?? 'admin@example.com',
    },
    registration: { invite_only: raw?.registration?.invite_only ?? false },
    storage: {
      default_quota_bytes: storage?.default_quota_bytes ?? 100_000_000_000,
      max_upload_bytes: storage?.max_upload_bytes ?? 500_000_000,
      trash_retention_days: storage?.trash_retention_days ?? 30,
      versioning: storage?.versioning ?? true,
    },
    ai: {
      enabled: ai?.enabled ?? true,
      index_new_uploads_by_default: ai?.index_new_uploads_by_default ?? true,
      reingest_on_update: ai?.reingest_on_update ?? false,
      process_media: ai?.process_media ?? true,
      descriptions_enabled: ai?.descriptions_enabled ?? true,
      provider_id: ai?.provider_id ?? '',
      chat_model: ai?.chat_model ?? '',
      embedding_model: ai?.embedding_model ?? '',
      embedding_dimensions: ai?.embedding_dimensions ?? 768,
      ingest: {
        chunk_size: ingest?.chunk_size ?? 1500,
        chunk_overlap: ingest?.chunk_overlap ?? 200,
        video_frames: ingest?.video_frames ?? 4,
        video_audio_seconds: ingest?.video_audio_seconds ?? 120,
        pdf_pages: ingest?.pdf_pages ?? 10,
        max_media_bytes: ingest?.max_media_bytes ?? 50_000_000,
        max_text_bytes: ingest?.max_text_bytes ?? 2_000_000,
      },
      retrieval_min_score: ai?.retrieval_min_score ?? 0.55,
      retrieval_score_ratio: ai?.retrieval_score_ratio ?? 0.94,
    },
    security: {
      require_mfa: raw?.security?.require_mfa ?? false,
      session_lifetime_hours: raw?.security?.session_lifetime_hours ?? 720,
      activity_retention_days: raw?.security?.activity_retention_days ?? 90,
    },
    webdav: {
      enabled: raw?.webdav?.enabled ?? false,
    },
  };
}

function errorStatus(error: unknown): number | undefined {
  return (error as { response?: { status?: number } })?.response?.status;
}

function withCurrentOption(options: (string | { label: string; value: string })[], value: string) {
  if (options.some((entry) => (typeof entry === 'string' ? entry : entry.value) === value)) return options;
  return [...options, { label: value, value }];
}

const EMBEDDING_CAPABILITIES = new Set(['embedding', 'embeddings', 'embed']);
const CHAT_CAPABILITIES = new Set(['completion', 'chat', 'generate']);

function modelCapabilities(model: AdminModel): Set<string> {
  return new Set((model.capabilities ?? []).map((capability) => capability.trim().toLowerCase()).filter(Boolean));
}

function isEmbeddingCapable(model: AdminModel): boolean {
  const capabilities = modelCapabilities(model);
  return model.embedding === true || [...capabilities].some((capability) => EMBEDDING_CAPABILITIES.has(capability));
}

function isChatCapable(model: AdminModel): boolean {
  const capabilities = modelCapabilities(model);
  const explicitChat = [...capabilities].some((capability) => CHAT_CAPABILITIES.has(capability));
  const embedding = isEmbeddingCapable(model);
  // Embedding models may also report vision/audio capabilities; do not treat
  // them as chat models unless they explicitly advertise completion/chat.
  if (embedding && !explicitChat) return false;
  return model.chat === true || explicitChat;
}

function embeddingModelName(model: AdminModel): string {
  return model.name ?? '';
}

function NumberRow({
  label,
  hint,
  value,
  min,
  max,
  step,
  suffix,
  change,
}: {
  label: string;
  hint: string;
  value: number;
  min?: number;
  max?: number;
  step?: number;
  suffix?: string;
  change: (value: number) => void;
}) {
  return (
    <Row label={label} hint={hint}>
      <div className="flex shrink-0 items-center gap-2">
        <Input
          aria-label={label}
          type="number"
          className="h-10 w-32 text-right"
          value={Number.isFinite(value) ? value : ''}
          min={min}
          max={max}
          step={step}
          onChange={(event) => {
            const next = Number(event.target.value);
            if (Number.isFinite(next)) change(next);
          }}
        />
        {suffix && <span className="w-10 text-[13px] text-muted-foreground">{suffix}</span>}
      </div>
    </Row>
  );
}

function General({
  draft,
  setDraft,
  dirty,
  reset,
  save,
  saving,
}: {
  draft: FullSettings;
  setDraft: (next: FullSettings) => void;
  dirty: boolean;
  reset: () => void;
  save: () => Promise<void>;
  saving: boolean;
}) {
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (!draft.workspace.name.trim()) {
          toast.error('Enter a workspace name.');
          return;
        }
        if (!draft.workspace.contact_email.trim()) {
          toast.error('Enter an admin contact email.');
          return;
        }
        void save();
      }}
    >
      <ConfigTitle title="Workspace details" subtitle="Manage your organization and its membership policy." />
      <div className="config-fields">
        <div className="field">
          <Label htmlFor="workspace-name">Workspace name</Label>
          <Input
            id="workspace-name"
            value={draft.workspace.name}
            maxLength={80}
            onChange={(event) =>
              setDraft({ ...draft, workspace: { ...draft.workspace, name: event.target.value } })
            }
            required
          />
        </div>
        <div className="field">
          <Label htmlFor="admin-contact">Admin contact</Label>
          <Input
            id="admin-contact"
            type="email"
            value={draft.workspace.contact_email}
            onChange={(event) =>
              setDraft({ ...draft, workspace: { ...draft.workspace, contact_email: event.target.value } })
            }
            required
          />
        </div>
      </div>
      <h3 className="config-section-label">Membership</h3>
      <ToggleRow
        label="Invite-only registration"
        hint="When enabled, new accounts can only be created with a valid invitation from a system administrator."
        value={draft.registration.invite_only}
        change={(invite_only) => setDraft({ ...draft, registration: { invite_only } })}
      />
      <SaveRow dirty={dirty} reset={reset} saving={saving} />
    </form>
  );
}

function personForMember(member: AdminMember, currentEmail: string): Person {
  const name = member.name?.trim() || member.email?.split('@')[0] || 'Member';
  return {
    id: member.email?.toLowerCase() === currentEmail.toLowerCase() ? 'me' : member.id ?? '',
    name,
    email: member.email ?? '',
    role: member.system_admin ? 'System admin' : 'Member',
    invited: false,
  };
}

function MemberRole({
  member,
  onChange,
  disabled,
}: {
  member: AdminMember;
  onChange: (role: string) => void;
  disabled?: boolean;
}) {
  const value = member.system_admin ? 'System admin' : 'Member';
  return (
    <Choice
      label={`Role for ${member.name || member.email}`}
      className="w-36 sm:w-[148px]"
      value={value}
      options={roles}
      onValueChange={onChange}
      disabled={disabled}
    />
  );
}

function Members() {
  const { currentUser, refreshSession } = useWorkspace();
  const [members, setMembers] = useState<AdminMember[]>([]);
  const [invitations, setInvitations] = useState<AdminInvitation[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [inviteOpen, setInviteOpen] = useState(false);
  const [inviteEmail, setInviteEmail] = useState('');
  const [inviteRole, setInviteRole] = useState('Member');
  const [inviteDays, setInviteDays] = useState('7');
  const [inviteBusy, setInviteBusy] = useState(false);
  const [delivery, setDelivery] = useState<AdminInvitationDelivery | null>(null);
  const [confirmDisable, setConfirmDisable] = useState<AdminMember | null>(null);

  const load = useCallback(async () => {
    setLoadError(null);
    try {
      const [loadedMembers, loadedInvitations] = await Promise.all([listAdminMembers(), listAdminInvitations()]);
      setMembers(loadedMembers);
      setInvitations(loadedInvitations);
    } catch (error) {
      setLoadError(adminApiError(error, 'Could not load members and invitations.'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function changeRole(member: AdminMember, role: string) {
    const id = member.id;
    if (!id) return;
    setBusyId(id);
    try {
      const updated = await updateAdminMember(id, { system_admin: role === 'System admin' });
      setMembers((list) => list.map((item) => (item.id === id ? updated : item)));
      toast.success('Role updated');
      const wasSelf = member.email?.toLowerCase() === currentUser.email.toLowerCase();
      if (wasSelf) await refreshSession();
      await load();
    } catch (error) {
      toast.error(adminApiError(error, 'Could not update this member.'));
      await load();
    } finally {
      setBusyId(null);
    }
  }

  async function setDisabled(member: AdminMember, disabled: boolean) {
    const id = member.id;
    if (!id) return;
    setBusyId(id);
    try {
      const updated = await updateAdminMember(id, { disabled });
      setMembers((list) => list.map((item) => (item.id === id ? updated : item)));
      setConfirmDisable(null);
      toast.success(disabled ? 'Member disabled' : 'Member reactivated');
      const wasSelf = member.email?.toLowerCase() === currentUser.email.toLowerCase();
      if (wasSelf) await refreshSession();
      await load();
    } catch (error) {
      toast.error(adminApiError(error, 'Could not update this member.'));
      await load();
    } finally {
      setBusyId(null);
    }
  }

  async function revokeSessions(member: AdminMember) {
    const id = member.id;
    if (!id) return;
    setBusyId(id);
    try {
      await revokeMemberSessions(id);
      toast.success('Sessions revoked');
    } catch (error) {
      toast.error(adminApiError(error, 'Could not revoke member sessions.'));
    } finally {
      setBusyId(null);
    }
  }

  async function submitInvite(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (inviteBusy) return;
    const email = inviteEmail.trim().toLowerCase();
    if (!email) {
      toast.error('Enter an email address.');
      return;
    }
    setInviteBusy(true);
    try {
      const created = await createAdminInvitation({
        email,
        system_admin: inviteRole === 'System admin',
        expires_in_days: Number(inviteDays),
      });
      setInviteOpen(false);
      setInviteEmail('');
      setInviteRole('Member');
      setInviteDays('7');
      setDelivery(created);
      toast.success(created.email_sent ? 'Invitation created and emailed' : 'Invitation created');
      await load();
    } catch (error) {
      toast.error(adminApiError(error, 'Could not create the invitation.'));
    } finally {
      setInviteBusy(false);
    }
  }

  async function resendInvitation(invitation: AdminInvitation) {
    const id = invitation.id;
    if (!id) return;
    setBusyId(id);
    try {
      const next = await resendAdminInvitation(id, 7);
      setDelivery(next);
      toast.success(next.email_sent ? 'Invitation resent' : 'Invitation link regenerated');
      await load();
    } catch (error) {
      toast.error(adminApiError(error, 'Could not resend the invitation.'));
    } finally {
      setBusyId(null);
    }
  }

  async function revokeInvitation(invitation: AdminInvitation) {
    const id = invitation.id;
    if (!id) return;
    setBusyId(id);
    try {
      await revokeAdminInvitation(id);
      toast.success('Invitation revoked');
      await load();
    } catch (error) {
      toast.error(adminApiError(error, 'Could not revoke the invitation.'));
    } finally {
      setBusyId(null);
    }
  }

  const pendingInvitations = useMemo(
    () => invitations.filter((invitation) => invitation.status === 'pending'),
    [invitations],
  );
  const recentInvitations = useMemo(
    () => invitations.filter((invitation) => invitation.status !== 'pending').slice(0, 10),
    [invitations],
  );

  if (loading) return <div className="py-10 text-sm text-muted-foreground">Loading members...</div>;
  if (loadError) {
    return (
      <Empty icon={UserX} title="Could not load members" message={loadError}>
        <Button className="mt-2" variant="outline" onClick={() => void load()}>
          Try again
        </Button>
      </Empty>
    );
  }

  const currentEmail = currentUser.email.toLowerCase();

  return (
    <div>
      <ConfigTitle
        title="Members and invitations"
        subtitle="Control who has access to this workspace and which system administrators can manage it."
        action={
          <Button onClick={() => setInviteOpen(true)}>
            <UserPlus />
            Invite member
          </Button>
        }
      />
      {members.map((member) => {
        const id = member.id ?? '';
        const person = personForMember(member, currentEmail);
        const isSelf = member.email?.toLowerCase() === currentEmail;
        const disabled = Boolean(member.disabled);
        return (
          <ActionContextMenu
            key={id}
            actions={[
              {
                label: 'Copy email address',
                icon: Copy,
                onSelect: () => copyText(member.email ?? '', 'Email copied'),
              },
              {
                label: 'Revoke active sessions',
                icon: RotateCcw,
                onSelect: () => void revokeSessions(member),
              },
              ...(!isSelf
                ? [
                    {
                      label: disabled ? 'Reactivate member' : 'Disable member',
                      icon: disabled ? UserCheck : Ban,
                      break: true,
                      onSelect: () => (disabled ? void setDisabled(member, false) : setConfirmDisable(member)),
                    },
                  ]
                : []),
            ]}
          >
            <div className="member-row">
              <Portrait person={person} className="size-9 sm:size-10" />
              <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-center gap-2 font-[560]">
                  <span className="truncate">{person.name}</span>
                  {isSelf && <span className="shrink-0 text-xs font-medium text-muted-foreground">You</span>}
                  {disabled && (
                    <span className="shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
                      Disabled
                    </span>
                  )}
                </div>
                <p className="mt-0.5 truncate text-[13px] text-muted-foreground">
                  {person.email}
                  {member.used_bytes !== undefined && (
                    <span className="ml-2 text-muted-foreground/80">
                      {humanSize(member.used_bytes)} used
                    </span>
                  )}
                </p>
              </div>
              <MemberRole
                member={member}
                disabled={busyId === id}
                onChange={(role) => void changeRole(member, role)}
              />
              {!isSelf && (
                <button
                  className="icon-btn hover:text-destructive"
                  aria-label={disabled ? `Reactivate ${person.name}` : `Disable ${person.name}`}
                  disabled={busyId === id}
                  onClick={() => (disabled ? void setDisabled(member, false) : setConfirmDisable(member))}
                >
                  {disabled ? <UserCheck size={16} /> : <Ban size={16} />}
                </button>
              )}
            </div>
          </ActionContextMenu>
        );
      })}

      {pendingInvitations.length > 0 && (
        <>
          <h3 className="config-section-label">Pending invitations</h3>
          {pendingInvitations.map((invitation) => {
            const id = invitation.id ?? '';
            const expires = invitation.expires_at ? Date.parse(invitation.expires_at) : 0;
            return (
              <ActionContextMenu
                key={id}
                actions={[
                  {
                    label: 'Copy email address',
                    icon: Copy,
                    onSelect: () => copyText(invitation.email ?? '', 'Email copied'),
                  },
                  {
                    label: 'Resend invitation',
                    icon: RefreshCw,
                    onSelect: () => void resendInvitation(invitation),
                  },
                  {
                    label: 'Revoke invitation',
                    icon: Trash2,
                    danger: true,
                    break: true,
                    onSelect: () => void revokeInvitation(invitation),
                  },
                ]}
              >
                <div className="member-row">
                  <span className="grid size-9 shrink-0 place-items-center rounded-full border bg-muted/50 text-muted-foreground sm:size-10">
                    <KeyRound size={17} />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex min-w-0 items-center gap-2 font-[560]">
                      <span className="truncate">{invitation.email}</span>
                      <span className="shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-medium text-brand-text">
                        Pending
                      </span>
                    </div>
                    <p className="mt-0.5 truncate text-[13px] text-muted-foreground">
                      {invitation.system_admin ? 'System admin' : 'Member'}
                      {expires ? ` · expires ${dateLabel(expires)}` : ''}
                    </p>
                  </div>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={busyId === id}
                    onClick={() => void resendInvitation(invitation)}
                  >
                    <RefreshCw size={14} />
                    Resend
                  </Button>
                  <button
                    className="icon-btn hover:text-destructive"
                    aria-label={`Revoke invitation for ${invitation.email}`}
                    disabled={busyId === id}
                    onClick={() => void revokeInvitation(invitation)}
                  >
                    <Trash2 size={16} />
                  </button>
                </div>
              </ActionContextMenu>
            );
          })}
        </>
      )}

      {recentInvitations.length > 0 && (
        <>
          <h3 className="config-section-label">Recent invitations</h3>
          {recentInvitations.map((invitation) => (
            <div key={invitation.id} className="flex items-center gap-3 border-b py-3.5 text-[13px]">
              <span className="min-w-0 flex-1 truncate">{invitation.email}</span>
              <span className="text-muted-foreground">
                {invitation.system_admin ? 'System admin' : 'Member'}
              </span>
              <span className="w-20 text-right capitalize text-muted-foreground">{invitation.status}</span>
            </div>
          ))}
        </>
      )}

      <Dialog open={inviteOpen} onOpenChange={setInviteOpen}>
        <FormDialog
          title="Invite member"
          description="Create an invitation link. If email delivery is configured, the invitation is also emailed."
          submit={inviteBusy ? 'Creating...' : 'Create invitation'}
          disabled={inviteBusy || !inviteEmail.trim()}
          onSubmit={submitInvite}
        >
          <div className="field">
            <Label htmlFor="invite-email">Email address</Label>
            <Input
              id="invite-email"
              name="email"
              required
              type="email"
              placeholder="colleague@example.com"
              value={inviteEmail}
              onChange={(event) => setInviteEmail(event.target.value)}
            />
          </div>
          <div className="field">
            <Label>Role</Label>
            <Choice label="Invitation role" options={roles} value={inviteRole} onValueChange={setInviteRole} />
          </div>
          <div className="field">
            <Label>Expires in</Label>
            <Choice
              label="Invitation expiry"
              value={inviteDays}
              onValueChange={setInviteDays}
              options={[
                { label: '1 day', value: '1' },
                { label: '7 days', value: '7' },
                { label: '14 days', value: '14' },
                { label: '30 days', value: '30' },
              ]}
            />
          </div>
        </FormDialog>
      </Dialog>

      <Dialog open={!!delivery} onOpenChange={(open) => !open && setDelivery(null)}>
        {delivery && (
          <FormDialog
            title="Invitation ready"
            description={`Share this link with ${delivery.email || 'the invited member'}. Anyone with the link can register using that email address.`}
            submit="Done"
            onSubmit={(event) => {
              event.preventDefault();
              setDelivery(null);
            }}
          >
            <div className="field">
              <Label htmlFor="invite-link">Invitation link</Label>
              <div className="flex items-center gap-2">
                <Input id="invite-link" readOnly value={delivery.invite_url ?? ''} className="font-mono text-xs" />
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  aria-label="Copy invitation link"
                  onClick={() => copyText(delivery.invite_url ?? '', 'Invitation link copied')}
                >
                  <Copy size={16} />
                </Button>
              </div>
            </div>
            <p className="text-[13px] text-muted-foreground">
              {delivery.email_sent
                ? 'An invitation email was sent.'
                : delivery.email_error
                  ? `Email was not sent: ${delivery.email_error}`
                  : 'Email delivery is not configured. Copy the link and send it manually.'}
            </p>
          </FormDialog>
        )}
      </Dialog>

      <Dialog
        open={!!confirmDisable}
        onOpenChange={(open) => {
          if (!open) setConfirmDisable(null);
        }}
      >
        {confirmDisable && (
          <FormDialog
            title="Disable this member?"
            description={`${confirmDisable.name || confirmDisable.email} will be signed out and will no longer be able to access this workspace. Their files and data are preserved.`}
            submit={busyId === confirmDisable.id ? 'Disabling...' : 'Disable member'}
            disabled={busyId === confirmDisable.id}
            danger
            onSubmit={(event) => {
              event.preventDefault();
              void setDisabled(confirmDisable, true);
            }}
          />
        )}
      </Dialog>
    </div>
  );
}

function numericOptions(values: number[], unit: string) {
  return values.map((n) => ({ label: `${n} ${unit}`, value: String(n) }));
}

function StorageLimits({
  draft,
  setDraft,
  dirty,
  reset,
  save,
  saving,
}: {
  draft: FullSettings;
  setDraft: (next: FullSettings) => void;
  dirty: boolean;
  reset: () => void;
  save: () => Promise<void>;
  saving: boolean;
}) {
  const quotaGB = Math.max(1, Math.round(draft.storage.default_quota_bytes / GB));
  const uploadMB = Math.max(1, Math.round(draft.storage.max_upload_bytes / MB));
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void save();
      }}
    >
      <ConfigTitle
        title="Storage and limits"
        subtitle="Set default storage allowances and retention rules for members."
      />
      <SelectRow
        label="Storage per member"
        hint="Applied as the default quota for every member. Saving updates existing member quotas."
        value={String(quotaGB)}
        change={(quota) =>
          setDraft({
            ...draft,
            storage: { ...draft.storage, default_quota_bytes: Number(quota) * GB },
          })
        }
        options={withCurrentOption(numericOptions([50, 100, 250, 500, 1000, 2000], 'GB'), String(quotaGB))}
      />
      <SelectRow
        label="Maximum file size"
        hint="Applies to each file in an upload. Folder policies may enforce a lower limit."
        value={String(uploadMB)}
        change={(uploadSize) =>
          setDraft({ ...draft, storage: { ...draft.storage, max_upload_bytes: Number(uploadSize) * MB } })
        }
        options={withCurrentOption(numericOptions([10, 50, 100, 500, 1000], 'MB'), String(uploadMB))}
      />
      <SelectRow
        label="Trash retention"
        hint="Time to keep deleted items before permanent removal by the maintenance worker."
        value={String(draft.storage.trash_retention_days)}
        change={(trashDays) =>
          setDraft({
            ...draft,
            storage: { ...draft.storage, trash_retention_days: Number(trashDays) },
          })
        }
        options={withCurrentOption(
          numericOptions([7, 14, 30, 60, 90, 180, 365], 'days'),
          String(draft.storage.trash_retention_days),
        )}
      />
      <ToggleRow
        label="File versioning"
        hint="Keep previous versions when a file is replaced. When disabled, overwritten files permanently remove older versions."
        value={draft.storage.versioning}
        change={(versioning) => setDraft({ ...draft, storage: { ...draft.storage, versioning } })}
      />
      <SaveRow dirty={dirty} reset={reset} saving={saving} />
    </form>
  );
}

function IndexSettings({
  draft,
  setDraft,
  dirty,
  reset,
  save,
  saving,
}: {
  draft: FullSettings;
  setDraft: (next: FullSettings) => void;
  dirty: boolean;
  reset: () => void;
  save: () => Promise<void>;
  saving: boolean;
}) {
  const [status, setStatus] = useState<AdminAIStatus | null>(null);
  const [providers, setProviders] = useState<AdminProvider[]>([]);
  const [models, setModels] = useState<AdminModel[]>([]);
  const [modelsLoading, setModelsLoading] = useState(false);
  const [modelsError, setModelsError] = useState<string | null>(null);
  const [testing, setTesting] = useState(false);
  const [reindexing, setReindexing] = useState(false);
  const providerId = draft.ai.provider_id;

  const loadStatus = useCallback(async () => {
    try {
      setStatus(await getAdminAIStatus());
    } catch {
      /* Status is informational; save still works if the status call fails. */
    }
  }, []);

  const loadModels = useCallback(async (id: string) => {
    if (!id) return;
    setModelsLoading(true);
    setModelsError(null);
    try {
      setModels(await listAdminModels(id));
    } catch (error) {
      setModels([]);
      setModelsError(adminApiError(error, 'Could not load models from the provider.'));
    } finally {
      setModelsLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadStatus();
    void listAdminProviders()
      .then((items) => setProviders(items))
      .catch(() => undefined);
    const interval = window.setInterval(() => void loadStatus(), 5000);
    return () => window.clearInterval(interval);
  }, [loadStatus]);

  useEffect(() => {
    void loadModels(providerId);
  }, [loadModels, providerId]);

  const chatModels = useMemo(
    () =>
      withCurrentOption(
        models.filter((model) => isChatCapable(model)).map((model) => model.name ?? ''),
        draft.ai.chat_model,
      ).filter(Boolean) as string[],
    [models, draft.ai.chat_model],
  );
  const embeddingModels = useMemo(
    () =>
      models
        .filter((model) => isEmbeddingCapable(model))
        .map(embeddingModelName)
        .filter(Boolean) as string[],
    [models],
  );
  const embeddingModelSupported = embeddingModels.includes(draft.ai.embedding_model);
  const providerOptions = useMemo(() => {
    const list: { value: string; label: string }[] = providers.map((provider) => ({
      value: provider.id ?? '',
      label: `${provider.name ?? 'Provider'} (${provider.kind ?? 'ollama'})`,
    }));
    if (providerId && !list.some((entry) => entry.value === providerId)) {
      list.push({ value: providerId, label: providerId });
    }
    return list;
  }, [providers, providerId]);
  const selectedProvider = providerId || providerOptions[0]?.value || '';
  const counts = status?.counts;

  function updateAI(patch: Partial<FullSettings['ai']>) {
    setDraft({ ...draft, ai: { ...draft.ai, ...patch } });
  }
  function updateIngest(patch: Partial<FullSettings['ai']['ingest']>) {
    setDraft({ ...draft, ai: { ...draft.ai, ingest: { ...draft.ai.ingest, ...patch } } });
  }

  async function testProvider() {
    if (!providerId) return;
    setTesting(true);
    try {
      const result = await testAdminProvider(providerId);
      if (result.ok) toast.success('Provider connection succeeded');
      else toast.error(result.error || 'Provider connection failed');
      await loadStatus();
      await loadModels(providerId);
    } catch (error) {
      toast.error(adminApiError(error, 'Could not test the provider.'));
    } finally {
      setTesting(false);
    }
  }

  async function rebuild() {
    setReindexing(true);
    try {
      const queued = await reindexAllFiles();
      toast.success(`Reindex queued for ${queued} file${queued === 1 ? '' : 's'}`);
      await loadStatus();
    } catch (error) {
      toast.error(adminApiError(error, 'Could not start the index rebuild.'));
    } finally {
      setReindexing(false);
    }
  }

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void save();
      }}
    >
      <ConfigTitle
        title="AI and indexing"
        subtitle="Configure semantic file search, indexing defaults, and the active Ollama provider."
      />
      <ToggleRow
        label="AI Search and Chat"
        hint="Let members search file contents, ask questions, and index files with embeddings."
        value={draft.ai.enabled}
        change={(enabled) => updateAI({ enabled })}
      />
      {draft.ai.enabled && (
        <>
          <ToggleRow
            label="Index new uploads by default"
            hint="Turn on AI indexing by default in the upload dialog."
            value={draft.ai.index_new_uploads_by_default}
            change={(index_new_uploads_by_default) => updateAI({ index_new_uploads_by_default })}
          />
          <ToggleRow
            label="Allow reingestion on file update"
            hint="Allow updated files to be reingested automatically according to member preferences and folder policies. Off by default; when disabled, updates must be reindexed manually."
            value={draft.ai.reingest_on_update}
            change={(reingest_on_update) => updateAI({ reingest_on_update })}
          />
          <ToggleRow
            label="Process images and scanned pages with the embedding model"
            hint="Uses multimodal embeddings for images, audio, video frames, and scanned PDF pages. This is not text-only OCR."
            value={draft.ai.process_media}
            change={(process_media) => updateAI({ process_media })}
          />
          <ToggleRow
            label="AI file descriptions"
            hint="Allow members to generate and use LLM descriptions for files. When disabled, description actions are hidden and AI descriptions are excluded from search."
            value={draft.ai.descriptions_enabled}
            change={(descriptions_enabled) => updateAI({ descriptions_enabled })}
          />

          <h3 className="config-section-label">Provider and models</h3>
          <Row label="AI provider" hint="Ollama is supported now; additional providers can be added through the provider adapter interface.">
            <div className="flex shrink-0 items-center gap-2">
              <Choice
                label="AI provider"
                className="w-48"
                value={selectedProvider}
                options={providerOptions}
                onValueChange={(value) => updateAI({ provider_id: value })}
                disabled={providerOptions.length === 0}
              />
              <Button
                type="button"
                variant="outline"
                disabled={testing || !providerId}
                onClick={() => void testProvider()}
              >
                <ShieldCheck size={15} />
                {testing ? 'Testing...' : 'Test'}
              </Button>
            </div>
          </Row>
          <Row
            label="Provider status"
            hint={
              status?.provider_error ||
              status?.embedding_error ||
              'Connection health and model availability reported by the backend.'
            }
          >
            <span className="font-medium">
              {!status
                ? 'Checking...'
                : status.provider_healthy
                  ? 'Connected'
                  : status.provider_error || 'Unavailable'}
            </span>
          </Row>
          <Row
            label="Chat model"
            hint="Used by AI Chat and its read-only file tools. Tools, vision, and audio are detected from the model capabilities."
          >
            <Choice
              label="Chat model"
              className="w-60"
              value={draft.ai.chat_model}
              options={chatModels}
              onValueChange={(chat_model) => updateAI({ chat_model })}
              disabled={modelsLoading || chatModels.length === 0}
            />
          </Row>
          <Row
            label="Chat status"
            hint={status?.chat_reason || 'Function calling, vision, and audio are enabled when supported by the selected model.'}
          >
            <span className="text-right font-medium">
              {!status
                ? 'Checking...'
                : status.chat_available
                  ? `Available${status.chat_tools_enabled ? ' · tools' : ''}${status.chat_vision_enabled ? ' · vision' : ''}`
                  : `Unavailable${status.chat_reason ? ` · ${status.chat_reason}` : ''}`}
            </span>
          </Row>
          <Row
            label="Embedding model"
            hint={
              !modelsLoading && models.length > 0 && !embeddingModelSupported
                ? 'The currently selected model is not reported as embedding-capable by this provider. Choose an embedding-capable model.'
                : 'Used for semantic search and file ingestion. Only models reporting embedding capability are listed. Changing the model or dimensions re-embeds the workspace.'
            }
          >
            <Choice
              label="Embedding model"
              className="w-60"
              value={draft.ai.embedding_model}
              options={embeddingModels}
              onValueChange={(embedding_model) => updateAI({ embedding_model })}
              disabled={modelsLoading || embeddingModels.length === 0}
            />
          </Row>
          {modelsError && <p className="pt-2 text-[13px] text-destructive">{modelsError}</p>}
          <NumberRow
            label="Embedding dimensions"
            hint="Must match the embedding model output. Changing this recreates the vector collection and triggers a full reindex."
            value={draft.ai.embedding_dimensions}
            min={1}
            max={8192}
            change={(embedding_dimensions) => updateAI({ embedding_dimensions })}
          />
          <Row
            label="Embedding status"
            hint={status?.embedding_error || 'Embedding model availability and vector index health.'}
          >
            <span className="font-medium">
              {!status
                ? 'Checking...'
                : status.embedding_available
                  ? `Available · ${status.embedding_dimensions} dimensions`
                  : `Unavailable${status.embedding_error ? ` · ${status.embedding_error}` : ''}`}
            </span>
          </Row>

          <h3 className="config-section-label">Ingestion defaults</h3>
          <p className="mb-2 text-[13px] text-muted-foreground">
            Applied to new members and all existing default ingest profiles. Saving changes queues a reindex of active files.
          </p>
          <NumberRow
            label="Chunk size"
            hint="Maximum characters per text chunk."
            value={draft.ai.ingest.chunk_size}
            min={50}
            max={200000}
            suffix="chars"
            change={(chunk_size) => updateIngest({ chunk_size })}
          />
          <NumberRow
            label="Chunk overlap"
            hint="Characters shared between adjacent chunks. Must be smaller than chunk size."
            value={draft.ai.ingest.chunk_overlap}
            min={0}
            max={draft.ai.ingest.chunk_size - 1}
            suffix="chars"
            change={(chunk_overlap) => updateIngest({ chunk_overlap })}
          />
          <NumberRow
            label="Video frames"
            hint="Maximum frames sampled from each video for embedding."
            value={draft.ai.ingest.video_frames}
            min={1}
            max={100}
            change={(video_frames) => updateIngest({ video_frames })}
          />
          <NumberRow
            label="Video audio duration"
            hint="Maximum audio seconds extracted from each video."
            value={draft.ai.ingest.video_audio_seconds}
            min={1}
            max={3600}
            suffix="sec"
            change={(video_audio_seconds) => updateIngest({ video_audio_seconds })}
          />
          <NumberRow
            label="PDF page limit"
            hint="Maximum pages processed per PDF."
            value={draft.ai.ingest.pdf_pages}
            min={1}
            max={1000}
            suffix="pages"
            change={(pdf_pages) => updateIngest({ pdf_pages })}
          />
          <NumberRow
            label="Maximum media size"
            hint="Images, audio, video, and PDF files above this size are not embedded."
            value={Math.round(draft.ai.ingest.max_media_bytes / (1024 * 1024))}
            min={1}
            max={10000}
            suffix="MiB"
            change={(value) => updateIngest({ max_media_bytes: value * 1024 * 1024 })}
          />
          <NumberRow
            label="Maximum text size"
            hint="Maximum bytes read from a text file before chunking."
            value={Math.round(draft.ai.ingest.max_text_bytes / 1024)}
            min={1}
            max={100000}
            suffix="KiB"
            change={(value) => updateIngest({ max_text_bytes: value * 1024 })}
          />

          <h3 className="config-section-label">Retrieval</h3>
          <NumberRow
            label="Minimum relevance score"
            hint="Passages below this similarity score are ignored by RAG and AI search."
            value={draft.ai.retrieval_min_score}
            min={0}
            max={1}
            step={0.01}
            change={(retrieval_min_score) => updateAI({ retrieval_min_score })}
          />
          <NumberRow
            label="Relative score ratio"
            hint="Only passages close to the best match are returned. Lower is broader, higher is stricter."
            value={draft.ai.retrieval_score_ratio}
            min={0.01}
            max={1}
            step={0.01}
            change={(retrieval_score_ratio) => updateAI({ retrieval_score_ratio })}
          />

          <h3 className="config-section-label">Search index</h3>
          <Row
            label="Indexed files"
            hint={
              counts
                ? `${counts.indexed ?? 0} indexed, ${counts.pending ?? 0} pending, ${counts.processing ?? 0} processing, ${counts.failed ?? 0} failed, ${counts.skipped ?? 0} skipped of ${counts.total ?? 0}.`
                : 'Index status is loading.'
            }
          >
            <Button type="button" variant="outline" disabled={reindexing || !draft.ai.enabled} onClick={() => void rebuild()}>
              <RefreshCw className={reindexing ? 'animate-spin' : ''} />
              {reindexing ? 'Starting...' : 'Rebuild index'}
            </Button>
          </Row>
        </>
      )}
      <SaveRow dirty={dirty} reset={reset} saving={saving} />
    </form>
  );
}

function Access({
  draft,
  setDraft,
  dirty,
  reset,
  save,
  saving,
}: {
  draft: FullSettings;
  setDraft: (next: FullSettings) => void;
  dirty: boolean;
  reset: () => void;
  save: () => Promise<void>;
  saving: boolean;
}) {
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void save();
      }}
    >
      <ConfigTitle title="Security and access" subtitle="Set sign-in and activity retention policies for all members." />
      <Row label="Identity provider" hint="Sign-in, account recovery, and session management.">
        <span className="flex shrink-0 items-center gap-2 font-medium">
          <ShieldCheck size={18} />
          Ory Kratos
        </span>
      </Row>
      <ToggleRow
        label="Require two-step sign-in"
        hint="Members must use an authenticator app code (AAL2) before accessing files, AI, or the admin panel. Users without TOTP are directed to Settings → Security to enroll."
        value={draft.security.require_mfa}
        change={(require_mfa) => setDraft({ ...draft, security: { ...draft.security, require_mfa } })}
      />
      <SelectRow
        label="Session lifetime"
        hint="How long members stay signed in before reauthentication. Capped by the deployment Kratos session lifespan (720 hours)."
        value={String(draft.security.session_lifetime_hours)}
        change={(session) =>
          setDraft({
            ...draft,
            security: { ...draft.security, session_lifetime_hours: Number(session) },
          })
        }
        options={withCurrentOption(
          numericOptions([4, 8, 12, 24, 72, 168, 720], 'hours'),
          String(draft.security.session_lifetime_hours),
        )}
      />
      <SelectRow
        label="Activity retention"
        hint="How long administrative audit events are kept before automatic cleanup."
        value={String(draft.security.activity_retention_days)}
        change={(retention) =>
          setDraft({
            ...draft,
            security: { ...draft.security, activity_retention_days: Number(retention) },
          })
        }
        options={withCurrentOption(
          numericOptions([30, 60, 90, 180, 365, 730], 'days'),
          String(draft.security.activity_retention_days),
        )}
      />
      <ToggleRow
        label="WebDAV access"
        hint="Allow members to mount their personal drive as a network drive using per-device app passwords. Off by default."
        value={draft.webdav.enabled}
        change={(enabled) => setDraft({ ...draft, webdav: { ...draft.webdav, enabled } })}
      />
      <SaveRow dirty={dirty} reset={reset} saving={saving} />
    </form>
  );
}

function activityLabel(action: string): string {
  switch (action) {
    case 'settings.updated':
      return 'Updated workspace settings';
    case 'member.updated':
      return 'Updated a member';
    case 'member.sessions_revoked':
      return 'Revoked member sessions';
    case 'invitation.created':
      return 'Created an invitation';
    case 'invitation.resent':
      return 'Resent an invitation';
    case 'invitation.revoked':
      return 'Revoked an invitation';
    case 'invitation.accepted':
      return 'Accepted an invitation';
    case 'ai_provider.created':
      return 'Added an AI provider';
    case 'ai_provider.updated':
      return 'Updated an AI provider';
    case 'ai_provider.deleted':
      return 'Deleted an AI provider';
    case 'ai.reindexed':
      return 'Started an index rebuild';
    default:
      return action.replace(/[._]/g, ' ');
  }
}

function ActivityLog({ retentionDays }: { retentionDays: number }) {
  const { prefs } = useWorkspace();
  const [entries, setEntries] = useState<Awaited<ReturnType<typeof listAdminAudit>> | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setError(null);
    try {
      setEntries(await listAdminAudit(200, 0));
    } catch (err) {
      setError(adminApiError(err, 'Could not load the activity log.'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const visible = entries?.items ?? [];

  function exportLog() {
    const rows = visible.map((entry) => {
      const when = entry.created_at ? new Date(entry.created_at).toISOString() : '';
      const actor = entry.actor_name || entry.actor_email || 'System';
      return `${when}\t${actor}\t${entry.action ?? ''}\t${entry.target_type ?? ''}\t${entry.target_id ?? ''}`;
    });
    const file = new Blob([rows.join('\n')], { type: 'text/plain' });
    const url = URL.createObjectURL(file);
    const link = document.createElement('a');
    link.href = url;
    link.download = 'Folio admin activity.txt';
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 30000);
  }

  return (
    <div>
      <ConfigTitle
        title="Activity log"
        subtitle={`Administrative changes retained for up to ${retentionDays} days.`}
        action={
          <div className="flex items-center gap-2">
            <Button variant="outline" onClick={() => void load()} disabled={loading}>
              <RefreshCw size={15} className={loading ? 'animate-spin' : ''} />
              Refresh
            </Button>
            <Button variant="outline" onClick={exportLog} disabled={!visible.length}>
              <Download />
              Export log
            </Button>
          </div>
        }
      />
      {error && (
        <div className="flex items-center justify-between gap-3 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] text-destructive">
          <span>{error}</span>
          <button className="text-btn" onClick={() => void load()}>
            Retry
          </button>
        </div>
      )}
      {!error &&
        visible.map((entry) => {
          const when = entry.created_at ? Date.parse(entry.created_at) : 0;
          const actor = entry.actor_name || entry.actor_email || 'System';
          return (
            <div key={entry.id} className="flex items-center justify-between gap-4 border-b py-4">
              <div className="min-w-0">
                <div className="line-clamp-any">{activityLabel(entry.action ?? '')}</div>
                <div className="mt-0.5 text-[13px] text-muted-foreground">
                  {actor}
                  {entry.target_type ? ` · ${entry.target_type}` : ''}
                  {entry.target_id ? ` ${entry.target_id}` : ''}
                </div>
              </div>
              <time
                className="shrink-0 text-[13px] text-muted-foreground"
                title={when ? dateLabel(when, prefs.timezone, true) : undefined}
              >
                {when ? timeAgo(when, prefs.timezone) : ''}
              </time>
            </div>
          );
        })}
      {!error && !loading && !visible.length && <div className="py-8 text-muted-foreground">No recent events</div>}
      {loading && !entries && <div className="py-8 text-sm text-muted-foreground">Loading activity...</div>}
    </div>
  );
}

export function AdminPanel() {
  const { section, systemAdmin, systemAdminReady, go, refreshInstance } = useWorkspace();
  const [saved, setSaved] = useState<FullSettings | null>(null);
  const [draft, setDraft] = useState<FullSettings | null>(null);
  const [version, setVersion] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const loadSettings = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const response = await getAdminSettings();
      const normalized = normalizeSettings(response.settings);
      setSaved(normalized);
      setDraft(normalized);
      setVersion(response.version ?? 0);
    } catch (error) {
      setLoadError(adminApiError(error, 'Could not load admin settings.'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (systemAdmin) void loadSettings();
  }, [systemAdmin, loadSettings]);

  if (!systemAdminReady) {
    return <div className="py-14 text-center text-sm text-muted-foreground">Checking access...</div>;
  }
  if (!systemAdmin) {
    return (
      <Empty
        icon={ShieldCheck}
        title="System administrator access required"
        message="Only system administrators can view or change admin panel settings."
      >
        <Button className="mt-2" onClick={() => go('files')}>
          Back to files
        </Button>
      </Empty>
    );
  }

  const selected = Object.keys(sections).includes(section) ? section : 'general';
  if (loading || !draft || !saved) {
    if (loadError) {
      return (
        <SettingsPage sections={sections} selected={selected}>
          <Empty icon={ShieldCheck} title="Could not load admin settings" message={loadError}>
            <Button className="mt-2" variant="outline" onClick={() => void loadSettings()}>
              Try again
            </Button>
          </Empty>
        </SettingsPage>
      );
    }
    return <div className="py-14 text-center text-sm text-muted-foreground">Loading admin settings...</div>;
  }

  const dirty = JSON.stringify(draft) !== JSON.stringify(saved);
  const reset = () => setDraft(saved);

  async function save() {
    if (saving || !draft) return;
    setSaving(true);
    try {
      const response = await updateAdminSettings(draft as AdminSettings, version);
      const normalized = normalizeSettings(response.settings);
      setSaved(normalized);
      setDraft(normalized);
      setVersion(response.version ?? version);
      await refreshInstance();
      toast.success('Settings updated');
    } catch (error) {
      toast.error(adminApiError(error, 'Could not save settings.'));
      if (errorStatus(error) === 409) void loadSettings();
    } finally {
      setSaving(false);
    }
  }

  const shared = { draft, setDraft, dirty, reset, save, saving };

  return (
    <SettingsPage sections={sections} selected={selected}>
      {selected === 'general' && <General {...shared} />}
      {selected === 'members' && <Members />}
      {selected === 'storage' && <StorageLimits {...shared} />}
      {selected === 'ai' && <IndexSettings {...shared} />}
      {selected === 'security' && <Access {...shared} />}
      {selected === 'activity' && <ActivityLog retentionDays={saved.security.activity_retention_days} />}
    </SettingsPage>
  );
}
