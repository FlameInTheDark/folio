import { useCallback, useEffect, useState } from 'react';
import { HardDrive, History, LayoutDashboard, Settings2, ShieldCheck, Sparkles, UsersRound } from 'lucide-react';
import { toast } from 'sonner';
import { ActivityLog } from '@/components/admin/activity';
import { AISettings } from '@/components/admin/ai-settings';
import { Members } from '@/components/admin/members';
import { Overview } from '@/components/admin/overview';
import { Empty } from '@/components/common';
import { FormDialog } from '@/components/form-dialog';
import {
  ConfigTitle,
  SaveBar,
  SelectRow,
  SettingsPage,
  ToggleRow,
  type Sections,
} from '@/components/settings-layout';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { adminApiError, getAdminSettings, updateAdminSettings, type AdminSettings } from '@/lib/admin';
import {
  changedSections,
  normalizeSettings,
  saveEffects,
  type FullSettings,
  type SettingsSectionProps,
} from '@/lib/admin-settings';
import { GB, humanSize, MB } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';
import './admin.css';

const sections: Sections = {
  overview: { label: 'Overview', icon: LayoutDashboard },
  general: { label: 'General', icon: Settings2 },
  members: { label: 'Members', icon: UsersRound },
  storage: { label: 'Storage', icon: HardDrive },
  ai: { label: 'AI', icon: Sparkles },
  security: { label: 'Security', icon: ShieldCheck },
  activity: { label: 'Activity', icon: History },
};

/** Keeps a stored value selectable when it is not one of the usual choices. */
function choices(values: number[], current: number, label: (value: number) => string) {
  return [...new Set([...values, current])]
    .sort((a, b) => a - b)
    .map((value) => ({ value: String(value), label: label(value) }));
}

const days = (value: number) => `${value} day${value === 1 ? '' : 's'}`;
const hours = (value: number) => (value % 24 ? `${value} hours` : days(value / 24));

function General({ draft, update }: SettingsSectionProps) {
  return (
    <section>
      <ConfigTitle title="General" subtitle="The workspace and what members can use in it." />
      <div className="config-fields">
        <div className="field">
          <Label htmlFor="workspace-name">Workspace name</Label>
          <Input
            id="workspace-name"
            value={draft.workspace.name}
            maxLength={80}
            onChange={(event) => update('workspace', { name: event.target.value })}
          />
        </div>
        <div className="field">
          <Label htmlFor="admin-contact">Contact email</Label>
          <Input
            id="admin-contact"
            type="email"
            value={draft.workspace.contact_email}
            onChange={(event) => update('workspace', { contact_email: event.target.value })}
          />
        </div>
      </div>
      <h3 className="config-section-label">Joining</h3>
      <ToggleRow
        label="Invitation only"
        hint={
          draft.registration.invite_only
            ? 'New accounts need an invitation from an admin.'
            : 'Anyone who can open the sign-up page can create an account.'
        }
        value={draft.registration.invite_only}
        change={(invite_only) => update('registration', { invite_only })}
      />
      <h3 className="config-section-label">Features</h3>
      <ToggleRow
        label="Calendar"
        hint="Calendars in Folio, and syncing with calendar apps through CalDAV."
        value={draft.calendar.enabled}
        change={(enabled) => update('calendar', { enabled })}
      />
      <ToggleRow
        label="Network drives"
        hint="Members can open their files from their computer through WebDAV, with a separate password for each device."
        value={draft.webdav.enabled}
        change={(enabled) => update('webdav', { enabled })}
      />
    </section>
  );
}

function StorageLimits({ draft, update }: SettingsSectionProps) {
  const { storage } = draft;
  return (
    <section>
      <ConfigTitle title="Storage" subtitle="Limits that apply to every member." />
      <SelectRow
        label="Storage per member"
        value={String(storage.default_quota_bytes)}
        change={(value) => update('storage', { default_quota_bytes: Number(value) })}
        options={choices([10, 50, 100, 250, 500, 1000, 2000].map((n) => n * GB), storage.default_quota_bytes, humanSize)}
      />
      <SelectRow
        label="Largest file"
        hint="A folder can have a lower limit of its own."
        value={String(storage.max_upload_bytes)}
        change={(value) => update('storage', { max_upload_bytes: Number(value) })}
        options={choices([10, 50, 100, 500, 1000, 5000, 10000].map((n) => n * MB), storage.max_upload_bytes, humanSize)}
      />
      <SelectRow
        label="Keep files in Trash for"
        hint="After that they are deleted for good."
        value={String(storage.trash_retention_days)}
        change={(value) => update('storage', { trash_retention_days: Number(value) })}
        options={choices([7, 14, 30, 60, 90, 180, 365], storage.trash_retention_days, days)}
      />
      <ToggleRow
        label="Keep older versions"
        hint="Replacing a file keeps the one before it. Versions count toward the member’s storage."
        value={storage.versioning}
        change={(versioning) => update('storage', { versioning })}
      />
    </section>
  );
}

function Security({ draft, update }: SettingsSectionProps) {
  const { security } = draft;
  return (
    <section>
      <ConfigTitle title="Security" subtitle="How members sign in." />
      <ToggleRow
        label="Require two-step verification"
        hint="Members confirm each sign-in with a code from an authenticator app."
        value={security.require_mfa}
        change={(require_mfa) => update('security', { require_mfa })}
      />
      <SelectRow
        label="Sign in again after"
        value={String(security.session_lifetime_hours)}
        change={(value) => update('security', { session_lifetime_hours: Number(value) })}
        options={choices([4, 8, 12, 24, 72, 168, 720], security.session_lifetime_hours, hours)}
      />
      <SelectRow
        label="Keep the activity log for"
        value={String(security.activity_retention_days)}
        change={(value) => update('security', { activity_retention_days: Number(value) })}
        options={choices([30, 60, 90, 180, 365, 730], security.activity_retention_days, days)}
      />
      <SelectRow
        label="Keep notifications for"
        value={String(security.notification_retention_days)}
        change={(value) => update('security', { notification_retention_days: Number(value) })}
        options={choices([7, 30, 60, 90, 180, 365, 730], security.notification_retention_days, days)}
      />
    </section>
  );
}

export function AdminPanel() {
  const { section, systemAdmin, systemAdminReady, go, refreshInstance } = useWorkspace();
  const [saved, setSaved] = useState<FullSettings | null>(null);
  const [draft, setDraft] = useState<FullSettings | null>(null);
  const [version, setVersion] = useState(0);
  const [loadError, setLoadError] = useState('');
  const [saving, setSaving] = useState(false);
  const [confirming, setConfirming] = useState(false);

  const loadSettings = useCallback(async () => {
    setLoadError('');
    try {
      const response = await getAdminSettings();
      const settings = normalizeSettings(response.settings);
      setSaved(settings);
      setDraft(settings);
      setVersion(response.version ?? 0);
    } catch (error) {
      setLoadError(adminApiError(error, 'Could not load the settings.'));
    }
  }, []);

  useEffect(() => {
    if (systemAdmin) void loadSettings();
  }, [systemAdmin, loadSettings]);

  const changed = draft && saved ? changedSections(draft, saved) : [];
  const dirty = changed.length > 0;

  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);

  if (systemAdminReady && !systemAdmin)
    return (
      <Empty icon={ShieldCheck} title="For admins only" message="Ask an admin of this workspace if you need something changed.">
        <Button className="mt-2" onClick={() => go('files')}>
          Back to files
        </Button>
      </Empty>
    );

  const selected = section in sections ? section : 'overview';
  if (!draft || !saved)
    return (
      <SettingsPage sections={sections} selected={selected}>
        {loadError ? (
          <Empty icon={ShieldCheck} title="Could not load the settings" message={loadError}>
            <Button className="mt-2" variant="outline" onClick={() => void loadSettings()}>
              Try again
            </Button>
          </Empty>
        ) : (
          <p className="config-section-note py-5">Loading…</p>
        )}
      </SettingsPage>
    );

  const effects = saveEffects(draft, saved);
  const problem = !draft.workspace.name.trim()
    ? 'The workspace needs a name.'
    : !/^\S+@\S+$/.test(draft.workspace.contact_email.trim())
      ? 'The contact email is not a valid address.'
      : '';

  async function save() {
    if (saving || !draft) return;
    setSaving(true);
    try {
      const response = await updateAdminSettings(draft as AdminSettings, version);
      const settings = normalizeSettings(response.settings);
      setSaved(settings);
      setDraft(settings);
      setVersion(response.version ?? version);
      await refreshInstance();
      toast.success('Settings saved');
    } catch (error) {
      if ((error as { response?: { status?: number } })?.response?.status === 409) {
        toast.error('Someone else changed the settings in the meantime. Here is the latest version.');
        await loadSettings();
      } else toast.error(adminApiError(error, 'Could not save the settings.'));
    } finally {
      setSaving(false);
      setConfirming(false);
    }
  }

  function requestSave() {
    if (problem) {
      toast.error(problem);
      go('admin', 'general');
    } else if (effects.length) setConfirming(true);
    else void save();
  }

  const update: SettingsSectionProps['update'] = (key, patch) =>
    setDraft((current) => current && { ...current, [key]: { ...current[key], ...patch } });
  const shared = { draft, update };
  const elsewhere = changed.filter((key) => key !== selected);

  return (
    <SettingsPage sections={sections} selected={selected} marked={changed}>
      {selected === 'overview' && <Overview settings={saved} />}
      {selected === 'general' && <General {...shared} />}
      {selected === 'members' && <Members />}
      {selected === 'storage' && <StorageLimits {...shared} />}
      {selected === 'ai' && <AISettings {...shared} saved={saved} />}
      {selected === 'security' && <Security {...shared} />}
      {selected === 'activity' && <ActivityLog retentionDays={saved.security.activity_retention_days} />}
      {dirty && (
        <SaveBar
          saving={saving}
          reset={() => setDraft(saved)}
          save={requestSave}
          note={
            elsewhere.length
              ? `Unsaved changes in ${changed.map((key) => sections[key].label).join(' and ')}.`
              : undefined
          }
        />
      )}
      <Dialog open={confirming} onOpenChange={(open) => !saving && setConfirming(open)}>
        <FormDialog
          title="Save these changes?"
          description="This is what happens next:"
          submit={saving ? 'Saving…' : 'Save changes'}
          disabled={saving}
          onSubmit={(event) => {
            event.preventDefault();
            void save();
          }}
        >
          <ul className="effect-list">
            {effects.map((effect) => (
              <li key={effect}>{effect}</li>
            ))}
          </ul>
        </FormDialog>
      </Dialog>
    </SettingsPage>
  );
}
