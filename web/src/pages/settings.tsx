import { useEffect, useRef, useState, type FormEvent } from 'react';
import { ChevronRight, Copy, HardDrive, KeyRound, LogOut, Monitor, Plus, Trash2, Upload } from 'lucide-react';
import type { SettingsFlow } from '@ory/client-fetch';
import { toast } from 'sonner';
import {
  loadSettingsFlow,
  submitSettingsPassword,
  submitSettingsTotp,
  unlinkSettingsTotp,
} from '@/lib/auth';
import { useWorkspace } from '@/lib/workspace';
import { category, fileCount, humanSize, timeZones, totalBytes, type Item } from '@/lib/files';
import { copyText } from '@/lib/storage';
import { Row, ConfigTitle, SettingsPage, ToggleRow, SelectRow, SaveRow } from '@/components/settings-layout';
import { Choice } from '@/components/common';
import { FileIcon, Portrait } from '@/components/graphics';
import { FormDialog } from '@/components/form-dialog';
import { AvatarCropDialog } from '@/components/avatar-crop-dialog';
import {
  AVATAR_ACCEPT,
  avatarFileFromResult,
  avatarImageSrc,
  validateAvatarFile,
  type AvatarCropResult,
} from '@/lib/avatar';
import {
  removeCurrentUserAvatar,
  updateCurrentUserProfile,
  uploadCurrentUserAvatar,
  userApiError,
} from '@/lib/user';
import { StorageMeter } from '@/components/shell';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import {
  createWebDAVCredential,
  deleteWebDAVCredential,
  getWebDAVStatus,
  listWebDAVCredentials,
  webdavApiError,
  type WebDAVCredential,
  type WebDAVCreateResult,
  type WebDAVStatus,
} from '@/lib/webdav';
import { Label } from '@/components/ui/label';

const sections = {
  profile: 'Profile',
  preferences: 'Preferences',
  notifications: 'Notifications',
  security: 'Security',
  storage: 'Storage',
};

function Profile() {
  const { currentUser, setMembers, prefs, setPrefs, admin, addLog, session, go } = useWorkspace();
  const { avatar, name, email, role } = currentUser;
  const initial = { avatar, name, email, timezone: prefs.timezone };
  const [form, setForm] = useState(initial);
  const [cropFile, setCropFile] = useState<File | null>(null);
  const [removing, setRemoving] = useState(false);
  const [saving, setSaving] = useState(false);
  const dirty = JSON.stringify(initial) !== JSON.stringify(form);
  const picker = useRef<HTMLInputElement>(null);
  const lastAvatar = useRef(currentUser.avatar);
  const verifiedAddresses = session?.identity?.verifiable_addresses ?? [];
  const emailAddress =
    verifiedAddresses.find(
      (address) => address.via === 'email' && address.value.toLowerCase() === currentUser.email.toLowerCase(),
    ) ?? verifiedAddresses.find((address) => address.via === 'email');
  const needsVerification = Boolean(emailAddress && !emailAddress.verified);

  useEffect(() => {
    if (lastAvatar.current === currentUser.avatar) return;
    lastAvatar.current = currentUser.avatar;
    setForm((prev) => ({ ...prev, avatar: currentUser.avatar }));
  }, [currentUser.avatar]);

  function changePhoto(file?: File) {
    if (!file) return;
    const invalid = validateAvatarFile(file);
    if (invalid) {
      toast.error(invalid);
      return;
    }
    setCropFile(file);
  }

  async function uploadPhoto(result: AvatarCropResult) {
    try {
      await uploadCurrentUserAvatar(avatarFileFromResult(result));
    } catch (error) {
      throw new Error(userApiError(error, 'Could not upload your photo. Please try again.'));
    }
    const avatar = avatarImageSrc(result.dataUrl);
    setMembers((list) => list.map((person) => (person.id === 'me' ? { ...person, avatar } : person)));
    setForm((prev) => ({ ...prev, avatar }));
    setCropFile(null);
    toast.success('Profile photo updated');
  }

  async function removePhoto() {
    if (removing) return;
    setRemoving(true);
    try {
      const user = await removeCurrentUserAvatar();
      const avatar = avatarImageSrc(user.avatar);
      setMembers((list) =>
        list.map((person) =>
          person.id === 'me'
            ? { ...person, avatar, ...(user.name?.trim() ? { name: user.name.trim() } : {}) }
            : person,
        ),
      );
      setForm((prev) => ({ ...prev, avatar }));
      toast.success('Profile photo removed');
    } catch (error) {
      toast.error(userApiError(error, 'Could not remove your photo. Please try again.'));
    } finally {
      setRemoving(false);
    }
  }
  async function save(event: FormEvent) {
    event.preventDefault();
    if (saving) return;
    const nextName = form.name.trim();
    if (!nextName) {
      toast.error('Enter your name.');
      return;
    }
    setSaving(true);
    try {
      const user = await updateCurrentUserProfile(nextName);
      const { email, timezone, avatar } = form;
      const name = user.name?.trim() || nextName;
      const nextAvatar = user.avatar !== undefined ? avatarImageSrc(user.avatar) : avatar;
      setMembers((list) =>
        list.map((person) => (person.id === 'me' ? { ...person, avatar: nextAvatar, name, email } : person)),
      );
      setPrefs((prev) => ({ ...prev, timezone }));
      setForm({ ...form, avatar: nextAvatar, name });
      addLog('Updated account profile');
      toast.success('Profile updated');
    } catch (error) {
      toast.error(userApiError(error, 'Could not update your profile. Please try again.'));
    } finally {
      setSaving(false);
    }
  }
  return (
    <form onSubmit={save}>
      <ConfigTitle title="Your profile" subtitle="Manage how you appear in your workspace." />
      <div className="mt-7 flex flex-wrap items-center gap-3 sm:gap-4">
        <Portrait
          person={{ ...currentUser, avatar: form.avatar }}
          className="mr-1.5 size-[68px] text-2xl sm:size-[82px]"
        />
        <input
          className="hidden"
          type="file"
          ref={picker}
          aria-label="Upload profile photo"
          accept={AVATAR_ACCEPT}
          onChange={(e) => {
            changePhoto(e.target.files?.[0]);
            e.target.value = '';
          }}
        />
        <Button variant="outline" type="button" onClick={() => picker.current?.click()}>
          <Upload />
          Change photo
        </Button>
        {form.avatar && (
          <button
            className="icon-btn disabled:pointer-events-none disabled:opacity-50"
            type="button"
            aria-label="Remove photo"
            disabled={removing}
            onClick={() => void removePhoto()}
          >
            <Trash2 size={17} />
          </button>
        )}
      </div>
      <p className="mt-3 text-xs text-muted-foreground">
        PNG, JPEG or WebP up to 256 KB. Cropped to 512 × 512 and exported as WebP.
      </p>
      <AvatarCropDialog
        file={cropFile}
        onOpenChange={(open) => {
          if (!open) setCropFile(null);
        }}
        onConfirm={uploadPhoto}
      />
      {needsVerification && emailAddress && (
        <div className="mt-5 flex flex-wrap items-center justify-between gap-3 rounded-md border border-primary/25 bg-primary/5 px-3.5 py-3 text-[13px]">
          <span className="text-muted-foreground">
            Confirm <strong className="font-medium text-foreground">{emailAddress.value}</strong> to finish securing
            your account.
          </span>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => go('verification', '', { email: emailAddress.value })}
          >
            Verify email
          </Button>
        </div>
      )}
      <div className="config-fields">
        <div className="field">
          <Label htmlFor="display-name">Full name</Label>
          <Input
            id="display-name"
            value={form.name}
            required
            maxLength={64}
            onChange={(e) => setForm({ ...form, name: e.target.value })}
          />
        </div>
        <div className="field">
          <Label htmlFor="profile-email">Email address</Label>
          <Input
            id="profile-email"
            type="email"
            required
            value={form.email}
            onChange={(e) => setForm({ ...form, email: e.target.value })}
          />
        </div>
        <div className="field">
          <Label>Time zone</Label>
          <Choice
            label="Time zone"
            onValueChange={(timezone) => setForm({ ...form, timezone })}
            value={form.timezone}
            options={Object.keys(timeZones)}
          />
        </div>
        <div className="field">
          <Label htmlFor="workspace">Workspace</Label>
          <Input
            id="workspace"
            readOnly
            className="bg-muted text-muted-foreground"
            value={`${admin.workspace} (${role})`}
          />
        </div>
      </div>
      <SaveRow dirty={dirty} saving={saving} reset={() => setForm(initial)} />
    </form>
  );
}

function Preferences() {
  const { prefs, updatePreferences, admin } = useWorkspace();
  return (
    <section>
      <ConfigTitle title="Preferences" subtitle="Customize your workspace." />
      <SelectRow
        label="Appearance"
        hint="Use a light or dark theme, or follow your system setting."
        options={['Light', 'Dark', 'System']}
        value={prefs.theme}
        change={(theme) => updatePreferences({ theme })}
      />
      <SelectRow
        label="Default file view"
        hint="Choose how your file list opens."
        options={['List', 'Grid']}
        value={prefs.view}
        change={(view) => updatePreferences({ view })}
      />
      <ToggleRow
        label="Show recent files"
        hint="See the files you opened last at the top of My files."
        value={prefs.recent}
        change={(recent) => updatePreferences({ recent })}
      />
      <h3 className="config-section-label">AI Search</h3>
      <ToggleRow
        label="Include shared files"
        hint="Use files shared with you when searching across all files."
        value={prefs.sharedInSearch}
        change={(sharedInSearch) => updatePreferences({ sharedInSearch })}
      />
      <ToggleRow
        label="Save search and chat history"
        hint="Turning this off also clears your past searches and conversations from your account."
        value={prefs.aiHistory}
        change={(aiHistory) => {
          updatePreferences({ aiHistory });
          if (!aiHistory) toast.success('Search and chat history cleared');
        }}
      />
      <ToggleRow
        label="Index text file contents"
        hint="Allow file search to look inside plain text documents. File names and metadata are always searchable."
        value={prefs.indexContent}
        change={(indexContent) => updatePreferences({ indexContent })}
      />
      {admin.ai && admin.aiDescriptions && (
        <ToggleRow
          label="Generate AI descriptions on upload"
          hint="Automatically ask the AI model to describe new files for search and AI answers. You can still generate descriptions manually from a file's menu."
          value={prefs.generateDescriptions}
          change={(generateDescriptions) => updatePreferences({ generateDescriptions })}
        />
      )}
      {admin.ai && (
        <ToggleRow
          label="Reingest files after updates"
          hint={
            admin.reingestOnUpdate
              ? 'Automatically reingest a file after it is edited or overwritten. When off, use Reindex for AI Search from the file menu after updating it.'
              : 'Automatic reingestion on update is disabled by the workspace administrator. Updated files must be reindexed manually.'
          }
          value={prefs.reingestOnUpdate}
          change={(reingestOnUpdate) => updatePreferences({ reingestOnUpdate })}
          disabled={!admin.reingestOnUpdate}
        />
      )}
    </section>
  );
}

function Notifications() {
  const { prefs, updatePreferences } = useWorkspace();
  return (
    <section>
      <ConfigTitle title="Notification settings" subtitle="Choose which updates appear in your notifications." />
      <ToggleRow
        label="Sharing activity"
        hint="When someone shares a file or folder with you."
        value={prefs.shareUpdates}
        change={(shareUpdates) => updatePreferences({ shareUpdates })}
      />
      <ToggleRow
        label="AI indexing"
        hint="When your new files are ready for AI Search."
        value={prefs.indexUpdates}
        change={(indexUpdates) => updatePreferences({ indexUpdates })}
      />
      <ToggleRow
        label="Storage alerts"
        hint="When your account passes 90% of its storage limit."
        value={prefs.quotaUpdates}
        change={(quotaUpdates) => updatePreferences({ quotaUpdates })}
      />
    </section>
  );
}

interface TotpInfo {
  available: boolean;
  enabled: boolean;
  qr?: string;
  secret?: string;
}

function totpInfo(flow: SettingsFlow): TotpInfo {
  const nodes = flow.ui.nodes.filter((node) => node.group === 'totp');
  let enabled = false;
  let qr: string | undefined;
  let secret: string | undefined;

  for (const node of nodes) {
    const attributes = node.attributes as unknown as Record<string, unknown>;
    if (attributes.name === 'totp_unlink') enabled = true;
    if (node.type === 'img' && attributes.id === 'totp_qr' && typeof attributes.src === 'string') {
      qr = attributes.src;
    }
    if (node.type === 'text' && attributes.id === 'totp_secret_key') {
      const text = attributes.text;
      if (typeof text === 'string') {
        secret = text;
      } else if (typeof text === 'object' && text !== null) {
        const context = (text as { context?: unknown }).context;
        if (typeof context === 'object' && context !== null) {
          const value = (context as { secret?: unknown }).secret;
          if (typeof value === 'string') secret = value;
        }
        if (!secret) {
          const value = (text as { text?: unknown }).text;
          if (typeof value === 'string') secret = value;
        }
      }
    }
  }

  return { available: nodes.length > 0, enabled, qr, secret };
}

function formatWebDAVDate(value?: string) {
  if (!value) return 'Never';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return 'Never';
  return date.toLocaleString();
}

function WebDAVAccess() {
  const [status, setStatus] = useState<WebDAVStatus | null>(null);
  const [credentials, setCredentials] = useState<WebDAVCredential[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [label, setLabel] = useState('');
  const [readOnly, setReadOnly] = useState(false);
  const [saving, setSaving] = useState(false);
  const [created, setCreated] = useState<WebDAVCreateResult | null>(null);
  const [revoking, setRevoking] = useState<string | null>(null);

  async function load() {
    try {
      const [nextStatus, nextCredentials] = await Promise.all([getWebDAVStatus(), listWebDAVCredentials()]);
      setStatus(nextStatus);
      setCredentials(nextCredentials);
      setError(null);
    } catch (err) {
      setError(webdavApiError(err, 'Could not load WebDAV access settings.'));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, []);

  async function create(event: FormEvent) {
    event.preventDefault();
    if (saving) return;
    const nextLabel = label.trim();
    if (!nextLabel) {
      toast.error('Enter a name for this device.');
      return;
    }
    setSaving(true);
    try {
      const result = await createWebDAVCredential({ label: nextLabel, read_only: readOnly });
      setCreated(result);
      setCreateOpen(false);
      setLabel('');
      setReadOnly(false);
      await load();
    } catch (err) {
      toast.error(webdavApiError(err, 'Could not create a WebDAV password.'));
    } finally {
      setSaving(false);
    }
  }

  async function revoke(id: string) {
    setRevoking(id);
    try {
      await deleteWebDAVCredential(id);
      setCredentials((list) => list.filter((credential) => credential.id !== id));
      toast.success('WebDAV password revoked');
    } catch (err) {
      toast.error(webdavApiError(err, 'Could not revoke the WebDAV password.'));
    } finally {
      setRevoking(null);
    }
  }

  if (loading) return null;

  return (
    <>
      <div className="mt-10 border-t pt-2" />
      <ConfigTitle
        title="WebDAV access"
        subtitle="Mount your files as a network drive in Windows Explorer, macOS Finder, or a Linux file manager."
        action={
          status?.enabled ? (
            <Button
              variant="outline"
              onClick={() => {
                setLabel('');
                setReadOnly(false);
                setCreateOpen(true);
              }}
            >
              <Plus />
              Add password
            </Button>
          ) : undefined
        }
      />
      {error && (
        <p role="alert" className="mb-4 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] text-destructive">
          {error}
        </p>
      )}
      {!status?.enabled ? (
        <div className="rounded-md border bg-muted/30 px-4 py-3 text-[13px] leading-5 text-muted-foreground">
          WebDAV is disabled by an administrator. Enable it in Admin &gt; Security to connect a network drive.
        </div>
      ) : (
        <>
          <Row label="Connection URL" hint="Use this address in your WebDAV client. HTTPS is strongly recommended.">
            <div className="flex max-w-full items-center gap-2">
              <code className="truncate rounded bg-muted px-2 py-1 font-mono text-[12px]">{status.url}</code>
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                aria-label="Copy WebDAV URL"
                onClick={() => void copyText(status.url ?? '', 'WebDAV URL copied')}
              >
                <Copy />
              </Button>
            </div>
          </Row>
          <Row label="Username" hint="Use your Folio email address and an app password below.">
            <div className="flex max-w-full items-center gap-2">
              <code className="truncate rounded bg-muted px-2 py-1 font-mono text-[12px]">{status.username}</code>
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                aria-label="Copy WebDAV username"
                onClick={() => void copyText(status.username ?? '', 'WebDAV username copied')}
              >
                <Copy />
              </Button>
            </div>
          </Row>
          <h3 className="config-section-label">App passwords</h3>
          {credentials.length === 0 ? (
            <div className="rounded-md border border-dashed px-4 py-4 text-[13px] text-muted-foreground">
              No WebDAV passwords yet. Create one for each device that connects to your drive.
            </div>
          ) : (
            credentials.map((credential) => (
              <div className="config-row" key={credential.id}>
                <HardDrive size={22} />
                <div className="mr-auto min-w-0">
                  <div className="flex items-center gap-2">
                    <strong className="truncate font-[560]">{credential.label}</strong>
                    {credential.read_only && (
                      <span className="rounded-full border px-2 py-0.5 text-[11px] text-muted-foreground">Read-only</span>
                    )}
                  </div>
                  <p className="truncate">
                    Created {formatWebDAVDate(credential.created_at)} &middot; Last used{' '}
                    {formatWebDAVDate(credential.last_used_at)}
                  </p>
                </div>
                <Button
                  type="button"
                  variant="outline"
                  disabled={revoking === credential.id}
                  onClick={() => credential.id && void revoke(credential.id)}
                >
                  <Trash2 />
                  Revoke
                </Button>
              </div>
            ))
          )}
          <p className="mt-3 text-[12px] leading-5 text-muted-foreground">
            WebDAV passwords grant access to your files and can be used independently of two-step sign-in. Revoke any
            password you no longer use. Windows requires HTTPS for Basic authentication.
          </p>
        </>
      )}

      <Dialog open={createOpen} onOpenChange={(open) => !saving && setCreateOpen(open)}>
        <FormDialog
          title="Add WebDAV password"
          description="Create a separate password for a device or file manager. You will see it only once."
          onSubmit={create}
          submit={saving ? 'Creating...' : 'Create password'}
          disabled={saving}
        >
          <div className="field">
            <Label htmlFor="webdav-label">Device name</Label>
            <Input
              id="webdav-label"
              value={label}
              maxLength={80}
              placeholder="Work laptop"
              autoFocus
              onChange={(event) => setLabel(event.target.value)}
              required
            />
          </div>
          <label className="flex items-center justify-between gap-3 rounded-md border p-3">
            <span>
              <strong className="block text-[13px] font-[560]">Read-only access</strong>
              <span className="text-[12px] text-muted-foreground">Allow browsing and downloads, but block uploads, edits, moves, and deletes.</span>
            </span>
            <Switch aria-label="Read-only access" checked={readOnly} onCheckedChange={setReadOnly} />
          </label>
        </FormDialog>
      </Dialog>

      <Dialog open={Boolean(created)} onOpenChange={(open) => !open && setCreated(null)}>
        {created && (
          <DialogContent className="sm:max-w-[500px]">
            <DialogHeader>
              <DialogTitle>WebDAV password created</DialogTitle>
              <DialogDescription>
                Copy this password now. It is stored securely and cannot be shown again.
              </DialogDescription>
            </DialogHeader>
            <div className="grid gap-4 pt-1">
              <div className="rounded-md border bg-muted/40 p-3">
                <p className="text-xs text-muted-foreground">Password for &ldquo;{created.label}&rdquo;</p>
                <div className="mt-2 flex items-center gap-2">
                  <code className="flex-1 break-all font-mono text-[13px]">{created.password}</code>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    aria-label="Copy WebDAV password"
                    onClick={() => void copyText(created.password ?? '', 'WebDAV password copied')}
                  >
                    <Copy />
                  </Button>
                </div>
              </div>
              <div className="grid gap-2 rounded-md border p-3 text-[13px]">
                <div className="flex items-center gap-2">
                  <span className="w-20 shrink-0 text-muted-foreground">URL</span>
                  <code className="min-w-0 flex-1 truncate font-mono text-[12px]">{created.url}</code>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    aria-label="Copy WebDAV URL"
                    onClick={() => void copyText(created.url ?? '', 'WebDAV URL copied')}
                  >
                    <Copy />
                  </Button>
                </div>
                <div className="flex items-center gap-2">
                  <span className="w-20 shrink-0 text-muted-foreground">Username</span>
                  <code className="min-w-0 flex-1 truncate font-mono text-[12px]">{created.username}</code>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    aria-label="Copy WebDAV username"
                    onClick={() => void copyText(created.username ?? '', 'WebDAV username copied')}
                  >
                    <Copy />
                  </Button>
                </div>
                <div className="flex items-center gap-2">
                  <span className="w-20 shrink-0 text-muted-foreground">Password</span>
                  <span className="text-muted-foreground">Shown above</span>
                </div>
              </div>
              <p className="text-[12px] leading-5 text-muted-foreground">
                In Windows Explorer choose &ldquo;Map network drive&rdquo; and enter {created.url}. On macOS Finder use Go
                &gt; Connect to Server. On Linux use your file manager&rsquo;s &ldquo;Connect to Server&rdquo; option with
                davs:// or dav://.
              </p>
              <div className="flex justify-end">
                <Button type="button" onClick={() => setCreated(null)}>
                  Done
                </Button>
              </div>
            </div>
          </DialogContent>
        )}
      </Dialog>
    </>
  );
}

function Security() {
  const { signOut, admin, pendingSettingsFlow, setPendingSettingsFlow } = useWorkspace();
  const [password, setPassword] = useState(false);
  const [settingsFlow, setSettingsFlow] = useState<SettingsFlow | null>(null);
  const [loadingFlow, setLoadingFlow] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const autoOpened = useRef(false);
  const initialized = useRef(false);
  const lastTotpMessage = useRef<string | null>(null);
  const [totpStatus, setTotpStatus] = useState<'loading' | 'enabled' | 'disabled' | 'error'>('loading');
  const [totpSetup, setTotpSetup] = useState<{ qr?: string; secret?: string } | null>(null);
  const [totpNotice, setTotpNotice] = useState<string | null>(null);
  const [totpDialog, setTotpDialog] = useState<'setup' | 'disable' | null>(null);
  const [totpCode, setTotpCode] = useState('');
  const [totpBusy, setTotpBusy] = useState(false);
  const [totpError, setTotpError] = useState<string | null>(null);
  const totpEnabled = totpStatus === 'enabled';

  function applySecurityFlow(flow: SettingsFlow) {
    setSettingsFlow(flow);
    const info = totpInfo(flow);
    if (info.enabled) {
      setTotpStatus('enabled');
      setTotpSetup(null);
      setTotpNotice(null);
    } else if (info.available) {
      setTotpStatus('disabled');
      setTotpSetup(info.qr || info.secret ? { qr: info.qr, secret: info.secret } : null);
      setTotpNotice(null);
    } else {
      setTotpStatus('error');
      setTotpSetup(null);
      setTotpNotice('Two-step verification is not available for this account.');
    }
  }

  async function prepareSecurityFlow(flowId?: string): Promise<SettingsFlow | null> {
    setTotpBusy(true);
    setTotpError(null);
    try {
      const result = await loadSettingsFlow(flowId);
      if (result.kind === 'flow') {
        lastTotpMessage.current = null;
        applySecurityFlow(result.flow);
        return result.flow;
      }
      lastTotpMessage.current = result.message;
      if (result.kind === 'aal2') {
        setTotpStatus('enabled');
        setTotpSetup(null);
        setTotpNotice(result.message);
      } else {
        setTotpStatus('error');
        setTotpNotice(result.message);
      }
      return null;
    } catch {
      const message = 'Could not load your security settings. Please try again.';
      lastTotpMessage.current = message;
      setTotpStatus('error');
      setTotpNotice(message);
      return null;
    } finally {
      setTotpBusy(false);
    }
  }

  useEffect(() => {
    if (initialized.current) return;
    initialized.current = true;
    if (pendingSettingsFlow) return;
    void prepareSecurityFlow();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function openPassword(flowId?: string) {
    setPassword(true);
    setError(null);
    setLoadingFlow(true);
    try {
      const result = await loadSettingsFlow(flowId);
      if (result.kind === 'flow') {
        applySecurityFlow(result.flow);
      } else {
        setSettingsFlow(null);
        if (result.kind === 'aal2') {
          setTotpStatus('enabled');
          setTotpNotice(result.message);
        } else if (result.kind === 'refresh') {
          setTotpNotice(result.message);
        }
        setError(result.message);
      }
    } catch {
      setSettingsFlow(null);
      setError('Could not start password change. Please try again.');
    } finally {
      setLoadingFlow(false);
    }
  }

  useEffect(() => {
    if (!pendingSettingsFlow || autoOpened.current) return;
    autoOpened.current = true;
    const flowId = pendingSettingsFlow;
    setPendingSettingsFlow(null);
    void openPassword(flowId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pendingSettingsFlow]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (saving || loadingFlow) return;
    const form = event.currentTarget;
    const data = new FormData(form);
    const next = String(data.get('password') ?? '');
    const confirm = String(data.get('confirm') ?? '');
    if (next !== confirm) {
      setError('Passwords do not match.');
      return;
    }
    if (!next) {
      setError('Enter a new password.');
      return;
    }
    setError(null);
    setSaving(true);
    try {
      let flow = settingsFlow;
      if (!flow) {
        const loaded = await loadSettingsFlow();
        if (loaded.kind !== 'flow') {
          setSettingsFlow(null);
          setError(loaded.message);
          return;
        }
        flow = loaded.flow;
        applySecurityFlow(flow);
      }
      const result = await submitSettingsPassword(flow, next);
      if (result.kind === 'success') {
        form.reset();
        setPassword(false);
        setSettingsFlow(null);
        toast.success('Password updated.');
        void prepareSecurityFlow();
        return;
      }
      if (result.kind === 'flow') {
        applySecurityFlow(result.flow);
        setError(result.messages.join(' '));
        return;
      }
      if (result.kind === 'expired') {
        const loaded = await loadSettingsFlow();
        if (loaded.kind === 'flow') applySecurityFlow(loaded.flow);
        else setSettingsFlow(null);
        setError(result.message);
        return;
      }
      setError(result.message);
    } catch {
      setError('Could not update your password. Please try again.');
    } finally {
      setSaving(false);
    }
  }

  async function toggleTotp(next: boolean) {
    if (totpBusy || loadingFlow) return;
    setTotpError(null);
    const flow = await prepareSecurityFlow();
    if (!flow) {
      toast.error(lastTotpMessage.current ?? 'Could not load two-step verification settings. Please try again.');
      return;
    }
    const info = totpInfo(flow);
    if (next) {
      if (info.enabled) {
        toast.info('Two-step verification is already enabled.');
        return;
      }
      if (!info.available) {
        toast.error('Two-step verification is not available for this account.');
        return;
      }
      setTotpSetup({ qr: info.qr, secret: info.secret });
      setTotpCode('');
      setTotpDialog('setup');
      return;
    }
    if (!info.enabled) {
      toast.info('Two-step verification is already disabled.');
      return;
    }
    setTotpDialog('disable');
  }

  async function submitTotpSetup(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (totpBusy) return;
    const value = totpCode.trim();
    if (!/^\d{6}$/.test(value)) {
      setTotpError('Enter the 6-digit code from your authenticator app.');
      return;
    }
    const flow = settingsFlow;
    if (!flow) {
      setTotpError('Your security session expired. Close this dialog and try again.');
      return;
    }
    setTotpBusy(true);
    setTotpError(null);
    try {
      const result = await submitSettingsTotp(flow, value);
      if (result.kind === 'success') {
        setTotpDialog(null);
        setTotpCode('');
        setTotpStatus('enabled');
        setTotpSetup(null);
        setTotpNotice(null);
        setSettingsFlow(result.flow);
        toast.success('Two-step verification enabled.');
        const refreshed = await loadSettingsFlow();
        if (refreshed.kind === 'flow') applySecurityFlow(refreshed.flow);
        return;
      }
      if (result.kind === 'flow') {
        applySecurityFlow(result.flow);
        setTotpError(result.messages.join(' '));
        return;
      }
      if (result.kind === 'expired') {
        setTotpError(result.message);
        const refreshed = await loadSettingsFlow();
        if (refreshed.kind === 'flow') applySecurityFlow(refreshed.flow);
        return;
      }
      if (result.kind === 'refresh' || result.kind === 'aal2') {
        setTotpNotice(result.message);
      }
      setTotpError(result.message);
    } catch {
      setTotpError('Could not enable two-step verification. Please try again.');
    } finally {
      setTotpBusy(false);
    }
  }

  async function submitTotpDisable(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (totpBusy) return;
    const flow = settingsFlow;
    if (!flow) {
      setTotpError('Your security session expired. Close this dialog and try again.');
      return;
    }
    setTotpBusy(true);
    setTotpError(null);
    try {
      const result = await unlinkSettingsTotp(flow);
      if (result.kind === 'success') {
        setTotpDialog(null);
        setTotpStatus('disabled');
        setTotpSetup(null);
        setTotpNotice(null);
        setSettingsFlow(result.flow);
        toast.success('Two-step verification disabled.');
        const refreshed = await loadSettingsFlow();
        if (refreshed.kind === 'flow') applySecurityFlow(refreshed.flow);
        return;
      }
      if (result.kind === 'flow') {
        applySecurityFlow(result.flow);
        setTotpError(result.messages.join(' '));
        return;
      }
      if (result.kind === 'expired') {
        setTotpError(result.message);
        const refreshed = await loadSettingsFlow();
        if (refreshed.kind === 'flow') applySecurityFlow(refreshed.flow);
        return;
      }
      if (result.kind === 'refresh' || result.kind === 'aal2') {
        setTotpNotice(result.message);
      }
      setTotpError(result.message);
    } catch {
      setTotpError('Could not disable two-step verification. Please try again.');
    } finally {
      setTotpBusy(false);
    }
  }

  const totpHint =
    totpNotice ??
    (totpStatus === 'loading'
      ? 'Checking your two-step verification settings…'
      : totpEnabled
        ? 'Authenticator app verification is active when you sign in.'
        : 'Use an authenticator app to request a verification code after entering your password.');

  return (
    <section>
      <ConfigTitle
        title="Sign-in and security"
        subtitle="Manage your Ory Kratos password, two-step verification, and active session."
      />
      <Row label="Password" hint="Use at least eight characters.">
        <Button variant="outline" aria-label="Change password" onClick={() => void openPassword()}>
          <KeyRound />
          <span>
            Change<span className="max-sm:hidden"> password</span>
          </span>
        </Button>
      </Row>
      <ToggleRow
        label="Two-step sign-in"
        hint={admin.requireMfa && !totpEnabled ? `Required by your administrator. ${totpHint}` : totpHint}
        disabled={totpBusy || loadingFlow || totpStatus === 'loading' || (admin.requireMfa && totpEnabled)}
        value={totpEnabled}
        change={(next) => void toggleTotp(next)}
      />
      <h3 className="config-section-label">Active session</h3>
      <div className="config-row">
        <Monitor size={23} />
        <div className="mr-auto">
          <strong className="font-[560]">Current browser</strong>
          <p>This device</p>
        </div>
        <Button variant="outline" onClick={signOut}>
          <LogOut />
          Sign out
        </Button>
      </div>
      <WebDAVAccess />
      <Dialog
        open={password}
        onOpenChange={(open) => {
          setPassword(open);
          if (!open) {
            setError(null);
            setSettingsFlow(null);
          }
        }}
      >
        <FormDialog
          title="Change password"
          description="Choose a new password for your Ory Kratos account."
          onSubmit={submit}
          submit={saving ? 'Saving…' : loadingFlow ? 'Loading…' : 'Change password'}
          disabled={saving || loadingFlow}
        >
          {error && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] leading-5 text-destructive"
            >
              {error}
            </p>
          )}
          <div className="field">
            <Label htmlFor="password">New password</Label>
            <Input
              name="password"
              id="password"
              minLength={8}
              type="password"
              autoComplete="new-password"
              disabled={saving || loadingFlow}
              required
            />
          </div>
          <div className="field">
            <Label htmlFor="confirm">Confirm new password</Label>
            <Input
              name="confirm"
              id="confirm"
              minLength={8}
              type="password"
              autoComplete="new-password"
              disabled={saving || loadingFlow}
              required
            />
          </div>
        </FormDialog>
      </Dialog>
      <Dialog
        open={totpDialog === 'setup'}
        onOpenChange={(open) => {
          if (!open && !totpBusy) {
            setTotpDialog(null);
            setTotpError(null);
            setTotpCode('');
          }
        }}
      >
        <FormDialog
          title="Set up two-step verification"
          description="Scan the QR code with your authenticator app, then enter the 6-digit code to confirm setup."
          onSubmit={submitTotpSetup}
          submit={totpBusy ? 'Verifying…' : 'Verify and enable'}
          disabled={totpBusy}
        >
          {totpError && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] leading-5 text-destructive"
            >
              {totpError}
            </p>
          )}
          <div className="flex flex-col items-center gap-3">
            {totpSetup?.qr && (
              <img
                src={totpSetup.qr}
                alt="Authenticator app QR code"
                className="size-48 rounded-md border bg-white p-2"
              />
            )}
            {totpSetup?.secret && (
              <div className="w-full rounded-md border bg-muted/40 p-3">
                <p className="text-xs leading-5 text-muted-foreground">
                  Can’t scan the QR code? Enter this setup key manually:
                </p>
                <div className="mt-2 flex items-center gap-2">
                  <code className="flex-1 font-mono text-[13px] tracking-wide break-all">{totpSetup.secret}</code>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    aria-label="Copy setup key"
                    onClick={() => void copyText(totpSetup.secret ?? '', 'Setup key copied')}
                  >
                    <Copy />
                  </Button>
                </div>
              </div>
            )}
          </div>
          <div className="field">
            <Label htmlFor="totp-code">Verification code</Label>
            <Input
              id="totp-code"
              name="totp_code"
              required
              inputMode="numeric"
              maxLength={6}
              pattern="[0-9]{6}"
              value={totpCode}
              onChange={(e) => setTotpCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
              className="h-12! text-center text-lg! tracking-[.4em]"
              placeholder="000000"
              autoComplete="one-time-code"
              disabled={totpBusy}
            />
          </div>
        </FormDialog>
      </Dialog>
      <Dialog
        open={totpDialog === 'disable'}
        onOpenChange={(open) => {
          if (!open && !totpBusy) {
            setTotpDialog(null);
            setTotpError(null);
          }
        }}
      >
        <FormDialog
          title="Disable two-step verification?"
          description="You will no longer be asked for an authenticator app code when signing in. Your current authenticator setup will be removed."
          onSubmit={submitTotpDisable}
          submit={totpBusy ? 'Disabling…' : 'Disable two-step verification'}
          disabled={totpBusy}
          danger
        >
          {totpError && (
            <p
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] leading-5 text-destructive"
            >
              {totpError}
            </p>
          )}
        </FormDialog>
      </Dialog>
    </section>
  );
}

function Storage() {
  const { items, active, go, openItem } = useWorkspace();
  const owned = items.filter((item) => item.owner === 'me' && !item.color);
  const groups = new Map<string, Item[]>();
  for (const item of owned) {
    const type = category(item);
    const name = !active.includes(item)
      ? 'Trash'
      : type === 'Archive'
        ? 'Archives'
        : ['Audio', 'Video', 'Image'].includes(type)
          ? 'Photos and media'
          : type === 'Design'
            ? 'Design files'
            : 'Documents and other files';
    groups.set(name, [...(groups.get(name) ?? []), item]);
  }
  const largest = owned
    .filter((item) => active.includes(item))
    .sort((a, b) => b.size - a.size)
    .slice(0, 5);
  return (
    <section>
      <ConfigTitle
        title="Your storage"
        subtitle="Files you own count toward your limit, including items in Trash."
        action={
          <Button variant="outline" onClick={() => go('trash')}>
            <Trash2 />
            Manage trash
          </Button>
        }
      />
      <StorageMeter detailed />
      {[...groups.entries()]
        .sort((a, b) => totalBytes(b[1]) - totalBytes(a[1]))
        .map(([key, files]) => (
          <div className="flex items-center gap-3 border-b py-3.5" key={key}>
            <span className="font-medium">{key}</span>
            <span className="text-[13px] text-muted-foreground">{fileCount(files.length)}</span>
            <span className="ml-auto">{humanSize(totalBytes(files))}</span>
          </div>
        ))}
      {largest.length > 0 && <h3 className="config-section-label">Largest files</h3>}
      {largest.map((item) => (
        <button
          key={item.id}
          className="flex w-full items-center gap-3 border-b py-3.5 text-left hover:bg-muted"
          onClick={() => openItem(item)}
        >
          <FileIcon item={item} size={22} />
          <span className="flex-1 truncate font-medium">{item.name}</span>
          <span className="text-[13px] text-muted-foreground">{humanSize(item.size)}</span>
          <ChevronRight size={16} />
        </button>
      ))}
    </section>
  );
}

export function UserSettings() {
  const { section } = useWorkspace();
  const selected = Object.keys(sections).includes(section) ? section : 'profile';
  return (
    <SettingsPage sections={sections} selected={selected}>
      {selected === 'profile' && <Profile />}
      {selected === 'preferences' && <Preferences />}
      {selected === 'notifications' && <Notifications />}
      {selected === 'security' && <Security />}
      {selected === 'storage' && <Storage />}
    </SettingsPage>
  );
}
