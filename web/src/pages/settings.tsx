import { useEffect, useRef, useState, type FormEvent } from 'react';
import { ChevronRight, KeyRound, LogOut, Monitor, Trash2, Upload } from 'lucide-react';
import type { SettingsFlow } from '@ory/client-fetch';
import { toast } from 'sonner';
import { loadSettingsFlow, submitSettingsPassword } from '@/lib/auth';
import { useWorkspace } from '@/lib/workspace';
import { category, fileCount, humanSize, timeZones, totalBytes, type Item } from '@/lib/files';
import { useStored } from '@/lib/storage';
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
import { Label } from '@/components/ui/label';

const sections = {
  profile: 'Profile',
  preferences: 'Preferences',
  notifications: 'Notifications',
  security: 'Security',
  storage: 'Storage',
};

function Profile() {
  const { currentUser, setMembers, prefs, setPrefs, admin, addLog } = useWorkspace();
  const { avatar, name, email, role } = currentUser;
  const initial = { avatar, name, email, timezone: prefs.timezone };
  const [form, setForm] = useState(initial);
  const [cropFile, setCropFile] = useState<File | null>(null);
  const [removing, setRemoving] = useState(false);
  const [saving, setSaving] = useState(false);
  const dirty = JSON.stringify(initial) !== JSON.stringify(form);
  const picker = useRef<HTMLInputElement>(null);
  const lastAvatar = useRef(currentUser.avatar);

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
  const { prefs, updatePreferences } = useWorkspace();
  const [, setHistory] = useStored<unknown[]>('ai-history', []);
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
        hint="Turning this off also clears past searches and conversations on this device."
        value={prefs.aiHistory}
        change={(aiHistory) => {
          updatePreferences({ aiHistory });
          if (!aiHistory) {
            setHistory([]);
            toast.success('Search and chat history cleared');
          }
        }}
      />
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

function Security() {
  const { prefs, setPrefs, signOut, admin, pendingSettingsFlow, setPendingSettingsFlow } = useWorkspace();
  const [password, setPassword] = useState(false);
  const [settingsFlow, setSettingsFlow] = useState<SettingsFlow | null>(null);
  const [loadingFlow, setLoadingFlow] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const autoOpened = useRef(false);

  async function openPassword(flowId?: string) {
    setPassword(true);
    setError(null);
    setLoadingFlow(true);
    try {
      const result = await loadSettingsFlow(flowId);
      if (result.kind === 'flow') {
        setSettingsFlow(result.flow);
      } else {
        setSettingsFlow(null);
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
        setSettingsFlow(flow);
      }
      const result = await submitSettingsPassword(flow, next);
      if (result.kind === 'success') {
        form.reset();
        setPassword(false);
        setSettingsFlow(null);
        toast.success('Password updated.');
        return;
      }
      if (result.kind === 'flow') {
        setSettingsFlow(result.flow);
        setError(result.messages.join(' '));
        return;
      }
      if (result.kind === 'expired') {
        const loaded = await loadSettingsFlow();
        setSettingsFlow(loaded.kind === 'flow' ? loaded.flow : null);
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

  return (
    <section>
      <ConfigTitle
        title="Sign-in and security"
        subtitle="Manage your Ory Kratos password and active session."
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
        hint={
          admin.requireMfa
            ? 'Required by your administrator.'
            : 'Request a verification code after entering your password.'
        }
        disabled={admin.requireMfa}
        value={admin.requireMfa || prefs.twoStep}
        change={(twoStep) => setPrefs({ ...prefs, twoStep })}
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
