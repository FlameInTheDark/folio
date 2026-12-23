import { useEffect, useState } from 'react';
import { ArrowRight, CircleAlert, CircleCheck } from 'lucide-react';
import { ConfigTitle } from '@/components/settings-layout';
import {
  getAdminAIStatus,
  listAdminAudit,
  listAdminInvitations,
  listAdminMembers,
  type AdminAIStatus,
  type AdminInvitation,
  type AdminMember,
  type AdminResponseAudit,
} from '@/lib/admin';
import type { FullSettings } from '@/lib/admin-settings';
import { DAY, fileCount, humanSize } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';
import { ActivityRow } from './activity';

interface Snapshot {
  members?: AdminMember[];
  invitations?: AdminInvitation[];
  ai?: AdminAIStatus;
  audit?: AdminResponseAudit;
}

function plural(count: number, word: string) {
  return `${count} ${word}${count === 1 ? '' : 's'}`;
}

export function Overview({ settings }: { settings: FullSettings }) {
  const { go } = useWorkspace();
  const [data, setData] = useState<Snapshot | null>(null);

  useEffect(() => {
    let active = true;
    void Promise.allSettled([
      listAdminMembers(),
      listAdminInvitations(),
      getAdminAIStatus(),
      listAdminAudit(5, 0),
    ]).then(([members, invitations, ai, audit]) => {
      if (!active) return;
      setData({
        members: members.status === 'fulfilled' ? members.value : undefined,
        invitations: invitations.status === 'fulfilled' ? invitations.value : undefined,
        ai: ai.status === 'fulfilled' ? ai.value : undefined,
        audit: audit.status === 'fulfilled' ? audit.value : undefined,
      });
    });
    return () => {
      active = false;
    };
  }, []);

  const members = data?.members ?? [];
  const enabled = members.filter((member) => !member.disabled);
  const used = members.reduce((sum, member) => sum + (member.used_bytes ?? 0), 0);
  const counts = data?.ai?.counts;
  const waiting = (counts?.pending ?? 0) + (counts?.processing ?? 0);
  const pending = (data?.invitations ?? []).filter((invitation) => invitation.status === 'pending');

  const issues: { text: string; section: string }[] = [];
  if (data && settings.ai.enabled) {
    const { ai } = data;
    if (!ai) issues.push({ text: 'The state of AI search could not be checked.', section: 'ai' });
    else {
      if (!ai.provider_healthy) issues.push({ text: 'Folio cannot reach the server that runs the AI models.', section: 'ai' });
      else {
        if (!ai.chat_available) issues.push({ text: ai.chat_reason || 'Chat is unavailable.', section: 'ai' });
        if (!ai.embedding_available) issues.push({ text: 'New files are not being indexed for AI search.', section: 'ai' });
      }
      if (ai.counts?.failed) issues.push({ text: `${fileCount(ai.counts.failed)} could not be indexed.`, section: 'ai' });
    }
  }
  const nearlyFull = enabled.filter((member) => member.quota_bytes && (member.used_bytes ?? 0) > member.quota_bytes * 0.9);
  if (nearlyFull.length)
    issues.push({
      text:
        nearlyFull.length === 1
          ? `${nearlyFull[0].name || nearlyFull[0].email} has almost no storage left.`
          : `${plural(nearlyFull.length, 'member')} have almost no storage left.`,
      section: 'members',
    });
  const expiring = pending.filter((invitation) => Date.parse(invitation.expires_at ?? '') - Date.now() < 2 * DAY);
  if (expiring.length)
    issues.push({
      text: `${plural(expiring.length, 'invitation')} expire${expiring.length === 1 ? 's' : ''} within two days.`,
      section: 'members',
    });

  const stats = [
    {
      label: 'Members',
      value: data?.members ? String(enabled.length) : '–',
      detail: pending.length ? `${pending.length} invited` : plural(enabled.filter((m) => m.system_admin).length, 'admin'),
      section: 'members',
    },
    {
      label: 'Storage used',
      value: data?.members ? humanSize(used) : '–',
      detail: `${humanSize(settings.storage.default_quota_bytes)} per member`,
      section: 'storage',
    },
    {
      label: 'Files in AI search',
      value: settings.ai.enabled ? (counts ? (counts.indexed ?? 0).toLocaleString() : '–') : 'Off',
      detail: !settings.ai.enabled
        ? 'Turned off'
        : waiting
          ? `${waiting.toLocaleString()} waiting`
          : `of ${(counts?.total ?? 0).toLocaleString()}`,
      section: 'ai',
    },
  ];

  return (
    <section>
      <ConfigTitle title={settings.workspace.name} />
      <div className="admin-stats" aria-busy={!data}>
        {stats.map((stat) => (
          <button key={stat.label} type="button" onClick={() => go('admin', stat.section)}>
            <span>{stat.label}</span>
            <strong>{stat.value}</strong>
            <small>{data ? stat.detail : ' '}</small>
          </button>
        ))}
      </div>

      {data && (
        <div className="admin-issues">
          {issues.map((issue) => (
            <button key={issue.text} type="button" onClick={() => go('admin', issue.section)}>
              <CircleAlert size={18} />
              <span className="min-w-0 flex-1">{issue.text}</span>
              <ArrowRight size={16} />
            </button>
          ))}
          {!issues.length && (
            <p>
              <CircleCheck size={18} /> Everything is running normally.
            </p>
          )}
        </div>
      )}

      {Boolean(data?.audit?.items?.length) && (
        <>
          <div className="flex items-end justify-between">
            <h3 className="config-section-label">Recent changes</h3>
            <button type="button" className="text-btn mb-1.5" onClick={() => go('admin', 'activity')}>
              See all
            </button>
          </div>
          {data?.audit?.items?.map((entry) => <ActivityRow key={entry.id} entry={entry} members={members} />)}
        </>
      )}
    </section>
  );
}
