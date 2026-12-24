import { useEffect, useRef, useState, type FormEvent } from 'react';
import {
  Bell,
  Copy,
  HardDrive,
  KeyRound,
  LogOut,
  ShieldCheck,
  SlidersHorizontal,
  Smartphone,
  Trash2,
  Upload,
  UserRound,
  X,
} from 'lucide-react';
import type { SettingsFlow } from '@ory/client-fetch';
import { toast } from 'sonner';
import {
  loadSettingsFlow,
  submitSettingsPassword,
  submitSettingsTotp,
  unlinkSettingsTotp,
} from '@/lib/auth';
import { useWorkspace } from '@/lib/workspace';
import { reminderLabel } from '@/lib/calendar-dates';
import { readTimeFormat } from '@/lib/calendar-preferences';
import { timeZones } from '@/lib/files';
import { copyText } from '@/lib/storage';
import { TimeField, TimezoneField } from '@/components/calendar/date-fields';
import {
  ConfigAlert,
  ConfigTitle,
  Row,
  SaveBar,
  SelectRow,
  SettingsPage,
  ToggleRow,
  type Sections,
} from '@/components/settings-layout';
import { DeviceSettings } from '@/components/settings/devices';
import { StorageSettings } from '@/components/settings/storage';
import { Portrait } from '@/components/graphics';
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
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';

const sections: Sections = {
  profile: { label: 'Profile', icon: UserRound },
  preferences: { label: 'Preferences', icon: SlidersHorizontal },
  notifications: { label: 'Notifications', icon: Bell },
  security: { label: 'Sign-in', icon: ShieldCheck },
  devices: { label: 'Devices', icon: Smartphone },
  storage: { label: 'Storage', icon: HardDrive },
};

function Profile() {
  const { currentUser, setMembers, prefs, setPrefs, admin, addLog, session, go } = useWorkspace();
  const { avatar, name, email, role } = currentUser;
  const initial = { avatar, name, timezone: timeZones[prefs.timezone] ?? prefs.timezone };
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
      const { timezone, avatar } = form;
      const name = user.name?.trim() || nextName;
      const nextAvatar = user.avatar !== undefined ? avatarImageSrc(user.avatar) : avatar;
      setMembers((list) =>
        list.map((person) => (person.id === 'me' ? { ...person, avatar: nextAvatar, name } : person)),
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
      <ConfigTitle title="Profile" subtitle={`How others see you in ${admin.workspace}.`} />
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
      <AvatarCropDialog
        file={cropFile}
        onOpenChange={(open) => {
          if (!open) setCropFile(null);
        }}
        onConfirm={uploadPhoto}
      />
      {needsVerification && emailAddress && (
        <ConfigAlert tone="note">
          <span>Confirm {emailAddress.value} to finish securing your account.</span>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => go('verification', '', { email: emailAddress.value })}
          >
            Verify email
          </Button>
        </ConfigAlert>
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
          <Label>Time zone</Label>
          <TimezoneField
            className="w-full"
            value={form.timezone}
            onChange={(timezone) => setForm({ ...form, timezone })}
          />
        </div>
      </div>
      <h3 className="config-section-label">Account</h3>
      <Row label="Email address" hint="Used to sign in. It cannot be changed here.">
        <span className="line-clamp-any">{email}</span>
      </Row>
      <Row label="Role" hint={role === 'Member' ? undefined : 'You can manage this workspace in the admin panel.'}>
        <span>{role}</span>
      </Row>
      {dirty && <SaveBar saving={saving} reset={() => setForm(initial)} />}
    </form>
  );
}

function Preferences() {
  const { prefs, updatePreferences, admin, go } = useWorkspace();
  const [forgetting, setForgetting] = useState(false);
  return (
    <section>
      <ConfigTitle title="Preferences" subtitle="Changes are saved as you make them." />
      <SelectRow
        label="Appearance"
        options={[
          { value: 'Light', label: 'Light' },
          { value: 'Dark', label: 'Dark' },
          { value: 'System', label: 'Match my device' },
        ]}
        value={prefs.theme}
        change={(theme) => updatePreferences({ theme })}
      />
      <SelectRow
        label="Show files as"
        options={['List', 'Grid']}
        value={prefs.view}
        change={(view) => updatePreferences({ view })}
      />
      <ToggleRow
        label="Show recent files"
        hint="The files you opened last, at the top of My files."
        value={prefs.recent}
        change={(recent) => updatePreferences({ recent })}
      />
      <h3 className="config-section-label">Search and AI</h3>
      <ToggleRow
        label="Search inside text files"
        hint="File names are always searchable. This adds the words inside plain text documents."
        value={prefs.indexContent}
        change={(indexContent) => updatePreferences({ indexContent })}
      />
      {admin.ai ? (
        <>
          <ToggleRow
            label="Include files shared with me"
            hint="Lets AI search and chat use them when you look in all files."
            value={prefs.sharedInSearch}
            change={(sharedInSearch) => updatePreferences({ sharedInSearch })}
          />
          <ToggleRow
            label="Keep chat and search history"
            hint="Turning this off also deletes the history you have now."
            value={prefs.aiHistory}
            change={(aiHistory) => (aiHistory ? updatePreferences({ aiHistory }) : setForgetting(true))}
          />
          {admin.aiDescriptions && (
            <ToggleRow
              label="Describe new files with AI"
              hint="Writes a short description of each upload so it is easier to find. You can always do this for a single file from its menu."
              value={prefs.generateDescriptions}
              change={(generateDescriptions) => updatePreferences({ generateDescriptions })}
            />
          )}
          <ToggleRow
            label="Index files again when they change"
            hint={
              admin.reingestOnUpdate
                ? 'Otherwise AI keeps using the old version until you choose Reindex in the file menu.'
                : 'Turned off for this workspace by an administrator. Choose Reindex in a file’s menu after changing it.'
            }
            value={prefs.reingestOnUpdate && admin.reingestOnUpdate}
            change={(reingestOnUpdate) => updatePreferences({ reingestOnUpdate })}
            disabled={!admin.reingestOnUpdate}
          />
        </>
      ) : (
        <p className="config-section-note mt-3">AI search and chat are turned off for this workspace.</p>
      )}
      {admin.calendar && (
        <>
          <h3 className="config-section-label">Calendar</h3>
          <Row label="Week start, time format and more" hint="These live in the calendar itself, under View options.">
            <Button variant="outline" onClick={() => go('calendar')}>
              Open calendar
            </Button>
          </Row>
        </>
      )}
      <Dialog open={forgetting} onOpenChange={setForgetting}>
        <FormDialog
          title="Stop keeping history?"
          description="Your chats and searches are deleted now, and new ones disappear when you leave them. This cannot be undone."
          submit="Delete history"
          danger
          onSubmit={(event) => {
            event.preventDefault();
            updatePreferences({ aiHistory: false });
            setForgetting(false);
            toast.success('History deleted');
          }}
        />
      </Dialog>
    </section>
  );
}

function reminderOptionLabel(minutes: number, allDay: boolean) {
  if (!allDay) return reminderLabel(minutes);
  if (minutes === 0) return 'On the day';
  if (minutes % 10080 === 0) return minutes === 10080 ? '1 week before' : `${minutes / 10080} weeks before`;
  if (minutes % 1440 === 0) {
    const days = minutes / 1440;
    return `${days} day${days === 1 ? '' : 's'} before`;
  }
  return reminderLabel(minutes);
}

function ReminderPicker({
  label,
  hint,
  value,
  options,
  allDay = false,
  change,
}: {
  label: string;
  hint: string;
  value: number[];
  options: number[];
  allDay?: boolean;
  change: (value: number[]) => void;
}) {
  const available = options.filter((minutes) => !value.includes(minutes));
  function add(minutes: number) {
    change([...value, minutes].sort((a, b) => a - b));
  }
  function remove(minutes: number) {
    change(value.filter((entry) => entry !== minutes));
  }
  return (
    <div className="config-row">
      <div className="config-label">
        <div>{label}</div>
        <p>{hint}</p>
      </div>
      <div className="reminder-field">
        {value.map((minutes) => (
          <span key={minutes} className="config-chip">
            {reminderOptionLabel(minutes, allDay)}
            <button
              type="button"
              aria-label={`Remove ${reminderOptionLabel(minutes, allDay)}`}
              onClick={() => remove(minutes)}
            >
              <X size={13} />
            </button>
          </span>
        ))}
        {available.length > 0 && (
          <Select value="" onValueChange={(next) => add(Number(next))}>
            <SelectTrigger size="sm" className="shadow-none" aria-label={`Add ${label.toLowerCase()}`}>
              <SelectValue placeholder={value.length ? 'Add another' : 'Add a reminder'} />
            </SelectTrigger>
            <SelectContent position="popper">
              {available.map((minutes) => (
                <SelectItem key={minutes} value={String(minutes)}>
                  {reminderOptionLabel(minutes, allDay)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
    </div>
  );
}

function Notifications() {
  const { prefs, updatePreferences, admin } = useWorkspace();
  const enabled = prefs.notificationsEnabled;
  return (
    <section>
      <ConfigTitle title="Notifications" subtitle="What appears under the bell at the top of the page." />
      <ToggleRow
        label="Notifications"
        hint="Turn all notification categories on or off."
        value={enabled}
        change={(notificationsEnabled) => updatePreferences({ notificationsEnabled })}
      />
      <ToggleRow
        label="File uploads"
        hint="A file finished uploading."
        value={prefs.uploadUpdates}
        change={(uploadUpdates) => updatePreferences({ uploadUpdates })}
      />
      <ToggleRow
        label="Sharing"
        hint="Someone shares a file, folder, or calendar with you, or changes a shared calendar."
        value={prefs.shareUpdates}
        change={(shareUpdates) => updatePreferences({ shareUpdates })}
      />
      {admin.ai && (
        <ToggleRow
          label="AI indexing"
          hint="A new file is ready for AI search, or could not be indexed."
          value={prefs.indexUpdates}
          change={(indexUpdates) => updatePreferences({ indexUpdates })}
        />
      )}
      <ToggleRow
        label="Calendar reminders"
        hint="Reminders configured on your calendar events."
        value={prefs.calendarReminderUpdates}
        change={(calendarReminderUpdates) => updatePreferences({ calendarReminderUpdates })}
      />
      <ToggleRow
        label="Calendar changes"
        hint="Someone changes events on a calendar shared with you."
        value={prefs.calendarChangeUpdates}
        change={(calendarChangeUpdates) => updatePreferences({ calendarChangeUpdates })}
      />
      <ToggleRow
        label="Storage almost full"
        hint="You have used 90% of your storage."
        value={prefs.quotaUpdates}
        change={(quotaUpdates) => updatePreferences({ quotaUpdates })}
      />
      <h3 className="config-section-label">Calendar</h3>
      <Row label="All-day event time" hint="When reminders for all-day events are shown.">
        <div className="config-time">
          <TimeField
            value={prefs.allDayNotificationTime}
            onChange={(time) => updatePreferences({ allDayNotificationTime: time })}
            format={readTimeFormat()}
            label="All-day event notification time"
          />
        </div>
      </Row>
      <ReminderPicker
        label="Default timed reminders"
        hint="Applied to new timed events. You can still edit each event."
        value={prefs.defaultTimedReminders}
        options={[0, 5, 15, 30, 60, 120, 1440, 2880, 10080]}
        change={(defaultTimedReminders) => updatePreferences({ defaultTimedReminders })}
      />
      <ReminderPicker
        label="Default all-day reminders"
        hint="Applied to new all-day events at the all-day event time above."
        value={prefs.defaultAllDayReminders}
        options={[0, 1440, 2880, 10080]}
        allDay
        change={(defaultAllDayReminders) => updatePreferences({ defaultAllDayReminders })}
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
        ? 'You enter a code from your authenticator app each time you sign in.'
        : 'Asks for a code from an authenticator app after your password.');

  return (
    <section>
      <ConfigTitle
        title="Sign-in"
        subtitle="Your password and how you confirm it is you."
      />
      <Row label="Password" hint="At least eight characters.">
        <Button variant="outline" aria-label="Change password" onClick={() => void openPassword()}>
          <KeyRound />
          <span>
            Change<span className="max-sm:hidden"> password</span>
          </span>
        </Button>
      </Row>
      <ToggleRow
        label="Two-step verification"
        hint={admin.requireMfa && !totpEnabled ? `An administrator requires this. ${totpHint}` : totpHint}
        disabled={totpBusy || loadingFlow || totpStatus === 'loading' || (admin.requireMfa && totpEnabled)}
        value={totpEnabled}
        change={(next) => void toggleTotp(next)}
      />
      <Row label="This device" hint="Signs you out of Folio in this browser.">
        <Button variant="outline" onClick={signOut}>
          <LogOut />
          Sign out
        </Button>
      </Row>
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
          description="You will use it the next time you sign in."
          onSubmit={submit}
          submit={saving ? 'Saving…' : loadingFlow ? 'Loading…' : 'Change password'}
          disabled={saving || loadingFlow}
        >
          {error && <ConfigAlert>{error}</ConfigAlert>}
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
          {totpError && <ConfigAlert>{totpError}</ConfigAlert>}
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
          title="Turn off two-step verification?"
          description="Your password alone will be enough to sign in. To use it again you will have to set up your authenticator app from the start."
          onSubmit={submitTotpDisable}
          submit={totpBusy ? 'Turning off…' : 'Turn off'}
          disabled={totpBusy}
          danger
        >
          {totpError && <ConfigAlert>{totpError}</ConfigAlert>}
        </FormDialog>
      </Dialog>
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
      {selected === 'devices' && <DeviceSettings />}
      {selected === 'storage' && <StorageSettings />}
    </SettingsPage>
  );
}
