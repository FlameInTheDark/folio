import { useState, type FormEvent } from 'react';
import { Copy, Download, RefreshCw, ShieldCheck, Trash2, UserPlus } from 'lucide-react';
import { toast } from 'sonner';
import { ConfigTitle, Row, SaveRow, SelectRow, SettingsPage, ToggleRow } from '@/components/settings-layout';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Choice } from '@/components/common';
import { Portrait } from '@/components/graphics';
import { FormDialog } from '@/components/form-dialog';
import { ActionContextMenu } from '@/components/file-menu';
import { copyText } from '@/lib/storage';
import { category, dateLabel, DAY, GB, humanSize, indexStatus, makeId, timeAgo } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';
import { type Person } from '@/lib/sample';

const sections = {
  general: 'General',
  members: 'Members',
  storage: 'Storage',
  ai: 'AI & indexing',
  security: 'Security',
  activity: 'Activity',
};
const roles = ['Admin', 'Member', 'Viewer'];

function General() {
  const { admin, setAdmin, addLog } = useWorkspace();
  const [form, setForm] = useState(admin);
  const dirty = JSON.stringify(form) !== JSON.stringify(admin);
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        if (!form.workspace.trim()) {
          toast.error('Enter a workspace name.');
          return;
        }
        setAdmin(form);
        addLog('Updated workspace settings');
        toast.success('Workspace updated');
      }}
    >
      <ConfigTitle title="Workspace details" subtitle="Manage your organization and its default settings." />
      <div className="config-fields">
        <div className="field">
          <Label htmlFor="workspace-name">Workspace name</Label>
          <Input
            id="workspace-name"
            value={form.workspace}
            maxLength={80}
            onChange={(event) => setForm({ ...form, workspace: event.target.value })}
            required
          />
        </div>
        <div className="field">
          <Label htmlFor="admin-contact">Admin contact</Label>
          <Input
            id="admin-contact"
            type="email"
            value={form.contact}
            onChange={(event) => setForm({ ...form, contact: event.target.value })}
            required
          />
        </div>
      </div>
      <h3 className="config-section-label">Workspace defaults</h3>
      <SelectRow
        label="Data region"
        hint="Default location for new files and search indexes."
        options={['US West', 'US East', 'EU Central', 'Asia Pacific']}
        value={form.region}
        change={(region) => setForm({ ...form, region })}
      />
      <ToggleRow
        label="Invite-only registration"
        hint="Only people invited by an admin can join this workspace."
        value={form.inviteOnly}
        change={(inviteOnly) => setForm({ ...form, inviteOnly })}
      />
      <SaveRow dirty={dirty} reset={() => setForm(admin)} />
    </form>
  );
}

function Members() {
  const { members, setMembers, addLog } = useWorkspace();
  const [invite, setInvite] = useState(false);
  const [role, setRole] = useState('Member');
  const [remove, setRemove] = useState<Person>();
  function inviteMember(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const email = String(data.get('email')).trim().toLowerCase();
    if (members.some((member) => member.email.toLowerCase() === email)) {
      toast.error('This email already belongs to a member.');
      return;
    }
    const name = String(data.get('name')).trim() || email.split('@')[0];
    setMembers((list) => [...list, { id: makeId(), email, name, role, invited: true }]);
    addLog(`Invited ${email} as ${role}`);
    setInvite(false);
    setRole('Member');
    toast.success('Added a pending invitation');
  }
  return (
    <div>
      <ConfigTitle
        title="Members and roles"
        subtitle="Control who has access to this workspace."
        action={
          <Button onClick={() => setInvite(true)}>
            <UserPlus />
            Invite member
          </Button>
        }
      />
      {members.map((person) => (
        <ActionContextMenu
          key={person.id}
          actions={[
            {
              label: 'Copy email address',
              icon: Copy,
              onSelect: () => copyText(person.email, 'Email copied'),
            },
            ...(person.id === 'me'
              ? []
              : [
                  {
                    label: person.invited ? 'Revoke invitation' : 'Remove member',
                    icon: Trash2,
                    danger: true,
                    break: true,
                    onSelect: () => setRemove(person),
                  },
                ]),
          ]}
        >
          <div className="member-row">
            <Portrait person={person} className="size-9 sm:size-10" />
            <div className="min-w-0 flex-1">
              <div className="truncate font-[560]">
                {person.name}
                {person.invited && <span className="ml-2 text-xs font-medium text-brand-text">Pending</span>}
              </div>
              <p className="mt-0.5 truncate text-[13px] text-muted-foreground">{person.email}</p>
            </div>
            {person.id === 'me' ? (
              <span className="w-[133px] pl-3 text-[13px] font-medium text-muted-foreground sm:w-[162px]">
                Owner
              </span>
            ) : (
              <>
                <Choice
                  label={`Role for ${person.name}`}
                  className="w-24 sm:w-[117px]"
                  value={person.role}
                  options={roles}
                  onValueChange={(role) => {
                    setMembers((list) => list.map((u) => (u.id === person.id ? { ...u, role } : u)));
                    addLog(`Changed ${person.name}'s role to ${role}`);
                    toast.success('Role updated');
                  }}
                />
                <button
                  className="icon-btn hover:text-destructive"
                  aria-label={`Remove ${person.name}`}
                  onClick={() => setRemove(person)}
                >
                  <Trash2 size={16} />
                </button>
              </>
            )}
          </div>
        </ActionContextMenu>
      ))}
      <Dialog open={invite} onOpenChange={setInvite}>
        <FormDialog
          title="Invite member"
          description="Add a pending invitation to the demo. No email will be sent."
          submit="Create invitation"
          onSubmit={inviteMember}
        >
          <div className="field">
            <Label htmlFor="invite-email">Email address</Label>
            <Input id="invite-email" name="email" required type="email" placeholder="colleague@example.com" />
          </div>
          <div className="field">
            <Label htmlFor="invite-name">Full name (optional)</Label>
            <Input id="invite-name" name="name" maxLength={65} placeholder="Full name" />
          </div>
          <div className="field">
            <Label>Role</Label>
            <Choice label="Role" options={roles} value={role} onValueChange={setRole} />
          </div>
        </FormDialog>
      </Dialog>
      <Dialog
        open={!!remove}
        onOpenChange={(open) => {
          if (!open) setRemove(undefined);
        }}
      >
        {remove && (
          <FormDialog
            title={remove.invited ? 'Revoke invitation?' : 'Remove member?'}
            description={`${remove.name} will no longer have access to this workspace.`}
            submit={remove.invited ? 'Revoke' : 'Remove'}
            danger
            onSubmit={(event) => {
              event.preventDefault();
              setMembers((list) => list.filter((p) => p.id !== remove.id));
              addLog(`Removed ${remove.name} from this workspace`);
              toast.success('Member list updated');
              setRemove(undefined);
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

function StorageLimits() {
  const { admin, setAdmin, usage, addLog } = useWorkspace();
  return (
    <section>
      <ConfigTitle
        title="Storage and limits"
        subtitle="Set default storage allowances and retention rules for members."
      />
      <SelectRow
        label="Storage per member"
        hint={`Your current account uses ${humanSize(usage)}.`}
        value={admin.quota}
        change={(quota) => {
          if (Number(quota) * GB < usage) {
            toast.error('This limit is lower than your current usage.');
            return;
          }
          setAdmin({ ...admin, quota });
          addLog(`Set storage per member to ${quota} GB`);
        }}
        options={numericOptions([50, 100, 250, 500, 1000], 'GB')}
      />
      <SelectRow
        label="Maximum file size"
        hint="Applies to each file in an upload."
        value={admin.uploadSize}
        change={(uploadSize) => setAdmin({ ...admin, uploadSize })}
        options={numericOptions([10, 50, 100, 500, 1000], 'MB')}
      />
      <SelectRow
        label="Trash retention"
        hint="Time to keep deleted items before permanent removal."
        value={admin.trashDays}
        change={(trashDays) => setAdmin({ ...admin, trashDays })}
        options={numericOptions([7, 14, 30, 60, 90], 'days')}
      />
      <ToggleRow
        label="File versioning"
        hint="Keep previous versions when a file is replaced."
        value={admin.versioning}
        change={(versioning) => setAdmin({ ...admin, versioning })}
      />
    </section>
  );
}

function IndexSettings() {
  const { admin, setAdmin, active, update, addLog } = useWorkspace();
  const [confirm, setConfirm] = useState(false);
  const files = active.filter((i) => !i.color && category(i) !== 'Archive');
  const ready = files.filter((i) => indexStatus(i) === 'Indexed').length;
  const indexing = files.some((i) => indexStatus(i) === 'Indexing');
  return (
    <section>
      <ConfigTitle
        title="AI and indexing"
        subtitle="Configure search and chat for your workspace. This preview uses a local sample index."
      />
      <ToggleRow
        label="AI Search"
        hint="Let members search file contents and ask questions."
        value={admin.ai}
        change={(ai) => {
          setAdmin({ ...admin, ai });
          addLog(`${ai ? 'Enabled' : 'Disabled'} AI Search`);
        }}
      />
      {admin.ai && (
        <>
          <ToggleRow
            label="Index new uploads"
            hint="Turn on AI indexing by default in the upload dialog."
            value={admin.autoIndex}
            change={(autoIndex) => setAdmin({ ...admin, autoIndex })}
          />
          <ToggleRow
            label="Text recognition (OCR)"
            hint="Extract text from scanned documents and images."
            value={admin.recognition}
            change={(recognition) => setAdmin({ ...admin, recognition })}
          />
          <h3 className="config-section-label">Models and retrieval</h3>
          <SelectRow
            label="Chat model"
            hint="Generates answers based on the retrieved file content."
            value={admin.model}
            change={(model) => setAdmin({ ...admin, model })}
            options={['GPT-4o', 'GPT-4.1', 'Llama 3.3', 'Mistral Large']}
          />
          <SelectRow
            label="Embedding model"
            hint="Encodes text for semantic search."
            value={admin.embedding}
            change={(embedding) => setAdmin({ ...admin, embedding })}
            options={['text-embedding-3-small', 'text-embedding-3-large', 'bge-m3']}
          />
          <SelectRow
            label="Vector database"
            hint="Stores embeddings for your workspace."
            value={admin.provider}
            change={(provider) => setAdmin({ ...admin, provider })}
            options={['Qdrant', 'Weaviate', 'Pinecone', 'pgvector']}
          />
          <SelectRow
            label="Chunk size"
            hint="Maximum length of each section of text."
            value={admin.chunk}
            change={(chunk) => setAdmin({ ...admin, chunk })}
            options={numericOptions([256, 512, 1024, 2048], 'tokens')}
          />
          <Row label="Search index" hint={`${ready} of ${files.length} eligible files indexed.`}>
            <Button variant="outline" disabled={indexing || !files.length} onClick={() => setConfirm(true)}>
              <RefreshCw className={indexing ? 'animate-spin' : ''} />
              {indexing ? 'Indexing...' : 'Rebuild index'}
            </Button>
          </Row>
          <Dialog open={confirm} onOpenChange={setConfirm}>
            <FormDialog
              title="Rebuild the search index?"
              description="This will re-index all eligible files, including ones you previously left out. AI results will be unavailable for a few seconds."
              submit="Rebuild index"
              onSubmit={(event) => {
                event.preventDefault();
                update(
                  files.map((i) => i.id),
                  { indexAt: Date.now() + 5000 },
                );
                setConfirm(false);
                addLog('Started an index rebuild');
                toast.success('Index rebuild started');
              }}
            />
          </Dialog>
        </>
      )}
    </section>
  );
}

function Access() {
  const { admin, setAdmin } = useWorkspace();
  return (
    <section>
      <ConfigTitle title="Security and access" subtitle="Set the sign-in and sharing policies for all members." />
      <Row label="Identity provider" hint="Sign-in and account recovery interface.">
        <span className="flex shrink-0 items-center gap-2 font-medium">
          <ShieldCheck size={18} />
          Ory Kratos
        </span>
      </Row>
      <ToggleRow
        label="Require two-step sign-in"
        hint="Ask all members for a code after their password."
        value={admin.requireMfa}
        change={(requireMfa) => setAdmin({ ...admin, requireMfa })}
      />
      <SelectRow
        label="Session lifetime"
        hint="How long members stay signed in before reauthentication."
        value={admin.session}
        change={(session) => setAdmin({ ...admin, session })}
        options={numericOptions([4, 8, 12, 24, 72], 'hours')}
      />
      <ToggleRow
        label="Allow link sharing"
        hint="Let members create links to their files and folders."
        value={admin.sharing}
        change={(sharing) => setAdmin({ ...admin, sharing })}
      />
      <SelectRow
        label="Activity retention"
        hint="How long workspace activity is visible in the log."
        value={admin.retention}
        change={(retention) => setAdmin({ ...admin, retention })}
        options={numericOptions([30, 60, 90, 180, 365], 'days')}
      />
    </section>
  );
}

function ActivityLog() {
  const { activity, admin, prefs } = useWorkspace();
  const visible = activity.filter((entry) => Date.now() - entry.when < Number(admin.retention) * DAY);
  function exportLog() {
    const rows = visible.map((entry) => `${new Date(entry.when).toISOString()}\t${entry.text}`);
    const file = new Blob([rows.join('\n')], { type: 'text/plain' });
    const url = URL.createObjectURL(file);
    const link = document.createElement('a');
    link.href = url;
    link.download = 'Folio activity.txt';
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 30000);
  }
  return (
    <div>
      <ConfigTitle
        title="Activity log"
        subtitle={`Recent activity in the last ${admin.retention} days.`}
        action={
          <Button variant="outline" onClick={exportLog}>
            <Download />
            Export log
          </Button>
        }
      />
      {visible.map((entry) => (
        <div key={entry.id} className="flex items-center justify-between gap-3 border-b py-4">
          <span className="line-clamp-any">{entry.text}</span>
          <time
            className="shrink-0 text-[13px] text-muted-foreground"
            title={dateLabel(entry.when, prefs.timezone, true)}
          >
            {timeAgo(entry.when, prefs.timezone)}
          </time>
        </div>
      ))}
      {!visible.length && <div className="py-8 text-muted-foreground">No recent events</div>}
    </div>
  );
}

export function AdminPanel() {
  const { section } = useWorkspace();
  const selected = Object.keys(sections).includes(section) ? section : 'general';
  return (
    <SettingsPage sections={sections} selected={selected}>
      {selected === 'general' && <General />}
      {selected === 'members' && <Members />}
      {selected === 'storage' && <StorageLimits />}
      {selected === 'ai' && <IndexSettings />}
      {selected === 'security' && <Access />}
      {selected === 'activity' && <ActivityLog />}
    </SettingsPage>
  );
}
