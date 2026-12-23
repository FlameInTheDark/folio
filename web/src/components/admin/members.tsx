import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  Ban,
  Copy,
  LogOut,
  MailPlus,
  MoreHorizontal,
  Search,
  ShieldMinus,
  ShieldPlus,
  Trash2,
  UserCheck,
  UserPlus,
} from 'lucide-react';
import { toast } from 'sonner';
import { Choice } from '@/components/common';
import { FormDialog } from '@/components/form-dialog';
import { Portrait } from '@/components/graphics';
import { ConfigAlert, ConfigTitle } from '@/components/settings-layout';
import { CopyField } from '@/components/settings/devices';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  adminApiError,
  createAdminInvitation,
  listAdminInvitations,
  listAdminMembers,
  resendAdminInvitation,
  revokeAdminInvitation,
  revokeMemberSessions,
  updateAdminMember,
  type AdminInvitation,
  type AdminInvitationDelivery,
  type AdminMember,
} from '@/lib/admin';
import { dateLabel, humanSize } from '@/lib/files';
import { copyText } from '@/lib/storage';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';

const SEARCH_FROM = 8;

type Confirmation = {
  title: string;
  description: string;
  submit: string;
  danger?: boolean;
  run: () => Promise<unknown>;
  done: string;
  failed: string;
};

const ROLES = [
  { value: 'member', label: 'Member' },
  { value: 'admin', label: 'Admin' },
];

export function Members() {
  const { currentUser, refreshSession } = useWorkspace();
  const [members, setMembers] = useState<AdminMember[] | null>(null);
  const [invitations, setInvitations] = useState<AdminInvitation[]>([]);
  const [error, setError] = useState('');
  const [filter, setFilter] = useState('');
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState<Confirmation | null>(null);
  const [inviting, setInviting] = useState(false);
  const [email, setEmail] = useState('');
  const [role, setRole] = useState('member');
  const [days, setDays] = useState('7');
  const [delivery, setDelivery] = useState<AdminInvitationDelivery | null>(null);
  const ownEmail = currentUser.email.toLowerCase();

  const load = useCallback(async () => {
    try {
      const [people, invited] = await Promise.all([listAdminMembers(), listAdminInvitations()]);
      setMembers(people);
      setInvitations(invited);
      setError('');
    } catch (failure) {
      setError(adminApiError(failure, 'Could not load members.'));
    }
  }, []);

  useEffect(() => void load(), [load]);

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    if (busy) return false;
    setBusy(true);
    try {
      await action();
      if (done) toast.success(done);
      return true;
    } catch (failure) {
      toast.error(adminApiError(failure, failed));
      return false;
    } finally {
      setBusy(false);
      void load();
    }
  }

  const shown = useMemo(() => {
    const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
    return (members ?? [])
      .filter((member) => words.every((word) => `${member.name} ${member.email}`.toLowerCase().includes(word)))
      .sort((a, b) => Number(a.disabled) - Number(b.disabled));
  }, [members, filter]);
  const pending = invitations.filter((invitation) => invitation.status === 'pending');
  const past = invitations.filter((invitation) => invitation.status !== 'pending').slice(0, 10);

  function changeAdmin(member: AdminMember) {
    const name = member.name || member.email || 'this member';
    const self = member.email?.toLowerCase() === ownEmail;
    const admin = !member.system_admin;
    setConfirming({
      title: admin ? `Make ${name} an admin?` : self ? 'Give up your admin role?' : `Remove ${name} as an admin?`,
      description: admin
        ? 'Admins can change every setting, invite and block members, and make others admins.'
        : self
          ? 'You leave the admin panel right away. Another admin has to let you back in.'
          : 'They keep their account and files but can no longer open the admin panel.',
      submit: admin ? 'Make admin' : 'Remove admin',
      danger: !admin,
      run: async () => {
        await updateAdminMember(member.id ?? '', { system_admin: admin });
        if (self) await refreshSession();
      },
      done: admin ? `${name} is now an admin` : `${name} is no longer an admin`,
      failed: 'Could not change the role.',
    });
  }

  async function invite(event: FormEvent) {
    event.preventDefault();
    const ok = await run(
      async () =>
        setDelivery(
          await createAdminInvitation({
            email: email.trim().toLowerCase(),
            system_admin: role === 'admin',
            expires_in_days: Number(days),
          }),
        ),
      '',
      'Could not create the invitation.',
    );
    if (ok) setInviting(false);
  }

  return (
    <section>
      <ConfigTitle
        title="Members"
        subtitle="Everyone who can sign in to this workspace."
        action={
          <Button
            onClick={() => {
              setEmail('');
              setRole('member');
              setDays('7');
              setInviting(true);
            }}
          >
            <UserPlus />
            Invite
          </Button>
        }
      />
      {error && (
        <ConfigAlert>
          {error}
          <Button variant="outline" size="sm" onClick={() => void load()}>
            Try again
          </Button>
        </ConfigAlert>
      )}
      {(members?.length ?? 0) >= SEARCH_FROM && (
        <div className="relative my-4">
          <Search size={16} className="absolute top-1/2 left-3 -translate-y-1/2 text-muted-foreground" />
          <Input
            className="pl-9"
            value={filter}
            onChange={(event) => setFilter(event.target.value)}
            placeholder="Find a member"
            aria-label="Find a member"
          />
        </div>
      )}
      {!members && !error && <p className="config-section-note py-5">Loading…</p>}
      {shown.map((member) => {
        const self = member.email?.toLowerCase() === ownEmail;
        const name = member.name?.trim() || member.email?.split('@')[0] || 'Member';
        const share = member.quota_bytes ? Math.min(1, (member.used_bytes ?? 0) / member.quota_bytes) : 0;
        return (
          <div key={member.id} className={cn('config-list-row', member.disabled && 'is-disabled')}>
            <Portrait
              person={{ id: self ? 'me' : (member.id ?? ''), name, email: member.email ?? '', role: '', avatar: self ? currentUser.avatar : undefined }}
              className="size-10"
            />
            <div className="min-w-0 flex-1">
              <div className="flex min-w-0 items-center gap-2">
                <span className="truncate font-[540]">{name}</span>
                {self && <span className="text-[13.5px] text-muted-foreground">You</span>}
                {member.system_admin && <span className="config-tag warm">Admin</span>}
                {member.disabled && <span className="config-tag bad">Blocked</span>}
              </div>
              <p className="truncate">{member.email}</p>
            </div>
            <div className="member-usage" title={member.quota_bytes ? `of ${humanSize(member.quota_bytes)}` : undefined}>
              {humanSize(member.used_bytes ?? 0)}
              <span className={cn(share > 0.9 && 'full')}>
                <i style={{ width: `${Math.max(share * 100, share ? 3 : 0)}%` }} />
              </span>
            </div>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button type="button" className="icon-btn" aria-label={`Actions for ${name}`} disabled={busy}>
                  <MoreHorizontal size={18} />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={() => void copyText(member.email ?? '', 'Email copied')}>
                  <Copy /> Copy email
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => changeAdmin(member)}>
                  {member.system_admin ? <ShieldMinus /> : <ShieldPlus />}
                  {member.system_admin ? 'Remove as admin' : 'Make admin'}
                </DropdownMenuItem>
                <DropdownMenuItem
                  onSelect={() =>
                    setConfirming({
                      title: self ? 'Sign out everywhere?' : `Sign ${name} out everywhere?`,
                      description: 'Every browser has to sign in again. Connected devices keep working.',
                      submit: 'Sign out',
                      run: () => revokeMemberSessions(member.id ?? ''),
                      done: `${name} is signed out everywhere`,
                      failed: 'Could not sign them out.',
                    })
                  }
                >
                  <LogOut /> Sign out everywhere
                </DropdownMenuItem>
                {!self && (
                  <>
                    <DropdownMenuSeparator />
                    {member.disabled ? (
                      <DropdownMenuItem
                        onSelect={() =>
                          void run(
                            () => updateAdminMember(member.id ?? '', { disabled: false }),
                            `${name} can sign in again`,
                            'Could not unblock this member.',
                          )
                        }
                      >
                        <UserCheck /> Unblock
                      </DropdownMenuItem>
                    ) : (
                      <DropdownMenuItem
                        variant="destructive"
                        onSelect={() =>
                          setConfirming({
                            title: `Block ${name}?`,
                            description: 'They are signed out and cannot sign in until you unblock them. Their files are kept.',
                            submit: 'Block',
                            danger: true,
                            run: () => updateAdminMember(member.id ?? '', { disabled: true }),
                            done: `${name} is blocked`,
                            failed: 'Could not block this member.',
                          })
                        }
                      >
                        <Ban /> Block
                      </DropdownMenuItem>
                    )}
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        );
      })}
      {members && !shown.length && <p className="config-section-note py-5">No members match “{filter}”.</p>}

      {pending.length > 0 && <h3 className="config-section-label">Invited</h3>}
      {pending.map((invitation) => (
        <div key={invitation.id} className="config-list-row">
          <span className="invite-mark">
            <MailPlus size={18} />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span className="truncate font-[540]">{invitation.email}</span>
              {invitation.system_admin && <span className="config-tag warm">Admin</span>}
            </div>
            <p>{invitation.expires_at && `Expires ${dateLabel(Date.parse(invitation.expires_at))}`}</p>
          </div>
          <Button
            variant="outline"
            size="sm"
            disabled={busy}
            onClick={() =>
              void run(
                async () => setDelivery(await resendAdminInvitation(invitation.id ?? '', 7)),
                '',
                'Could not send the invitation again.',
              )
            }
          >
            New link
          </Button>
          <button
            type="button"
            className="icon-btn"
            aria-label={`Cancel the invitation for ${invitation.email}`}
            title="Cancel invitation"
            disabled={busy}
            onClick={() =>
              setConfirming({
                title: 'Cancel this invitation?',
                description: `The link sent to ${invitation.email} stops working.`,
                submit: 'Cancel invitation',
                danger: true,
                run: () => revokeAdminInvitation(invitation.id ?? ''),
                done: 'Invitation cancelled',
                failed: 'Could not cancel the invitation.',
              })
            }
          >
            <Trash2 size={16} />
          </button>
        </div>
      ))}

      {past.length > 0 && (
        <details className="past-invitations">
          <summary>Past invitations</summary>
          {past.map((invitation) => (
            <div key={invitation.id}>
              <span className="min-w-0 flex-1 truncate">{invitation.email}</span>
              <span className="text-muted-foreground">
                {invitation.status === 'accepted' ? 'Joined' : invitation.status === 'revoked' ? 'Cancelled' : 'Expired'}
              </span>
            </div>
          ))}
        </details>
      )}

      <Dialog open={inviting} onOpenChange={setInviting}>
        <FormDialog
          title="Invite someone"
          description="They get a link to create their account. It works once and only for this address."
          submit={busy ? 'Creating…' : 'Create invitation'}
          disabled={busy || !email.trim()}
          onSubmit={invite}
        >
          <div className="field">
            <Label htmlFor="invite-email">Email address</Label>
            <Input
              id="invite-email"
              type="email"
              required
              autoFocus
              placeholder="colleague@example.com"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
            />
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div className="field">
              <Label>Role</Label>
              <Choice label="Role" options={ROLES} value={role} onValueChange={setRole} />
            </div>
            <div className="field">
              <Label>Link works for</Label>
              <Choice
                label="Link works for"
                value={days}
                onValueChange={setDays}
                options={[
                  { label: '1 day', value: '1' },
                  { label: '7 days', value: '7' },
                  { label: '14 days', value: '14' },
                  { label: '30 days', value: '30' },
                ]}
              />
            </div>
          </div>
        </FormDialog>
      </Dialog>

      <Dialog open={Boolean(delivery)} onOpenChange={(open) => !open && setDelivery(null)}>
        {delivery && (
          <DialogContent className="sm:max-w-[480px]">
            <DialogHeader>
              <DialogTitle>{delivery.email_sent ? 'Invitation sent' : 'Send this link yourself'}</DialogTitle>
              <DialogDescription>
                {delivery.email_sent
                  ? `We emailed ${delivery.email}. You can also share the link directly.`
                  : `No email went out to ${delivery.email}${delivery.email_error ? '' : ' because email is not set up'}. The link is not shown again.`}
              </DialogDescription>
            </DialogHeader>
            {delivery.email_error && <ConfigAlert>{delivery.email_error}</ConfigAlert>}
            <CopyField value={delivery.invite_url} label="invitation link" wide />
            <DialogFooter>
              <Button onClick={() => setDelivery(null)}>Done</Button>
            </DialogFooter>
          </DialogContent>
        )}
      </Dialog>

      <Dialog open={Boolean(confirming)} onOpenChange={(open) => !busy && !open && setConfirming(null)}>
        {confirming && (
          <FormDialog
            title={confirming.title}
            description={confirming.description}
            submit={busy ? 'Working…' : confirming.submit}
            danger={confirming.danger}
            disabled={busy}
            onSubmit={(event) => {
              event.preventDefault();
              void run(confirming.run, confirming.done, confirming.failed).then(() => setConfirming(null));
            }}
          />
        )}
      </Dialog>
    </section>
  );
}
