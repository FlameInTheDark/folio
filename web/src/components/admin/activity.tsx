import { useCallback, useEffect, useState } from 'react';
import { Download } from 'lucide-react';
import { toast } from 'sonner';
import { ConfigAlert, ConfigTitle } from '@/components/settings-layout';
import { Button } from '@/components/ui/button';
import {
  adminApiError,
  listAdminAudit,
  listAdminMembers,
  type AdminMember,
  type AdminResponseAudit,
} from '@/lib/admin';
import { dateLabel, timeAgo } from '@/lib/files';
import { triggerDownload } from '@/lib/calendar';
import { useWorkspace } from '@/lib/workspace';

type Entry = NonNullable<AdminResponseAudit['items']>[number];
const PAGE = 50;
const EXPORT_PAGE = 200;
const EXPORT_LIMIT = 10000;

const REINDEX_REASONS: Record<string, string> = {
  embedding_model_changed: 'the search model changed',
  ingest_defaults_changed: 'indexing settings changed',
  ai_enabled: 'AI search was turned on',
  descriptions_changed: 'AI descriptions were turned on or off',
};

function describe(entry: Entry, members: AdminMember[]): string {
  const meta = (entry.metadata ?? {}) as Record<string, unknown>;
  const text = (key: string) => (typeof meta[key] === 'string' ? (meta[key] as string) : '');
  const member = members.find((item) => item.id === entry.target_id);
  const name = member?.name || member?.email || 'a member';
  const email = text('email') || 'someone';
  const server = text('name') ? `the AI server ${text('name')}` : 'an AI server';
  switch (entry.action) {
    case 'settings.updated':
      return 'Changed workspace settings';
    case 'member.updated': {
      const changes = [];
      if (typeof meta.system_admin === 'boolean')
        changes.push(meta.system_admin ? `Made ${name} an admin` : `Removed ${name} as an admin`);
      if (typeof meta.disabled === 'boolean')
        changes.push(meta.disabled ? `Blocked ${name}` : `Let ${name} back in`);
      return changes.join('. ') || `Changed ${name}`;
    }
    case 'member.sessions_revoked':
      return `Signed ${name} out everywhere`;
    case 'invitation.created':
      return `Invited ${email}${meta.system_admin ? ' as an admin' : ''}`;
    case 'invitation.resent':
      return `Sent ${email} a new invitation`;
    case 'invitation.revoked':
      return `Cancelled the invitation for ${email}`;
    case 'invitation.accepted':
      return text('email') ? `${text('email')} joined` : 'Accepted an invitation';
    case 'ai_provider.created':
      return `Added ${server}`;
    case 'ai_provider.updated':
      return `Changed ${server}`;
    case 'ai_provider.deleted':
      return `Removed ${server}`;
    case 'ai.reindexed': {
      const reason = REINDEX_REASONS[text('reason')];
      const files = typeof meta.files === 'number' ? ` ${meta.files.toLocaleString()} files` : ' all files';
      return `Started indexing${files} again${reason ? ` because ${reason}` : ''}`;
    }
    default:
      return (entry.action ?? 'Unknown change').replace(/[._]/g, ' ');
  }
}

export function ActivityRow({ entry, members }: { entry: Entry; members: AdminMember[] }) {
  const { prefs } = useWorkspace();
  const when = Date.parse(entry.created_at ?? '');
  return (
    <div className="config-list-row">
      <div className="min-w-0 flex-1">
        <div className="line-clamp-any">{describe(entry, members)}</div>
        <p>{entry.actor_name || entry.actor_email || 'Folio'}</p>
      </div>
      {Number.isFinite(when) && (
        <time
          className="shrink-0 text-[13.5px] text-muted-foreground"
          dateTime={entry.created_at}
          title={dateLabel(when, prefs.timezone, true)}
        >
          {timeAgo(when, prefs.timezone)}
        </time>
      )}
    </div>
  );
}

function csvCell(value: string) {
  // A leading =, +, - or @ would run as a formula when the file is opened in a spreadsheet.
  const safe = /^[=+\-@]/.test(value) ? `'${value}` : value;
  return `"${safe.replace(/"/g, '""')}"`;
}

export function ActivityLog({ retentionDays }: { retentionDays: number }) {
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [total, setTotal] = useState(0);
  const [members, setMembers] = useState<AdminMember[]>([]);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const load = useCallback(async (offset: number) => {
    setBusy(true);
    try {
      const page = await listAdminAudit(PAGE, offset);
      setEntries((current) => {
        // New events push older ones down, so the next page can repeat a few.
        const kept = offset ? (current ?? []) : [];
        const known = new Set(kept.map((entry) => entry.id));
        return [...kept, ...(page.items ?? []).filter((entry) => !known.has(entry.id))];
      });
      setTotal(page.total ?? 0);
      setError('');
    } catch (failure) {
      setError(adminApiError(failure, 'Could not load the activity log.'));
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    void load(0);
    listAdminMembers()
      .then(setMembers)
      .catch(() => undefined);
  }, [load]);

  async function download() {
    setBusy(true);
    try {
      const all: Entry[] = [];
      for (let offset = 0; offset < EXPORT_LIMIT; offset += EXPORT_PAGE) {
        const page = await listAdminAudit(EXPORT_PAGE, offset);
        all.push(...(page.items ?? []));
        if (!page.items?.length || all.length >= (page.total ?? 0)) break;
      }
      const rows = [
        ['Time', 'Person', 'Email', 'Change', 'Action'],
        ...all.map((entry) => [
          entry.created_at ?? '',
          entry.actor_name ?? '',
          entry.actor_email ?? '',
          describe(entry, members),
          entry.action ?? '',
        ]),
      ];
      const csv = rows.map((row) => row.map(csvCell).join(',')).join('\r\n');
      triggerDownload(new Blob(['\ufeff', csv], { type: 'text/csv' }), 'Folio activity.csv');
    } catch (failure) {
      toast.error(adminApiError(failure, 'Could not export the activity log.'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section>
      <ConfigTitle
        title="Activity"
        subtitle={`Changes made by admins, kept for ${retentionDays} days.`}
        action={
          <Button variant="outline" disabled={busy || !entries?.length} onClick={() => void download()}>
            <Download />
            Export
          </Button>
        }
      />
      {error && (
        <ConfigAlert>
          {error}
          <Button variant="outline" size="sm" disabled={busy} onClick={() => void load(0)}>
            Try again
          </Button>
        </ConfigAlert>
      )}
      {entries?.map((entry) => <ActivityRow key={entry.id} entry={entry} members={members} />)}
      {!error && !entries?.length && (
        <p className="config-section-note py-5">{entries ? 'No changes yet.' : 'Loading…'}</p>
      )}
      {entries && entries.length < total && (
        <Button variant="outline" className="mt-5" disabled={busy} onClick={() => void load(entries.length)}>
          {busy ? 'Loading…' : 'Show older'}
        </Button>
      )}
    </section>
  );
}
