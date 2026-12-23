import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { Copy, Laptop, Plus } from 'lucide-react';
import { toast } from 'sonner';
import { FormDialog } from '@/components/form-dialog';
import { ConfigAlert, ConfigTitle, Row } from '@/components/settings-layout';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { timeAgo } from '@/lib/files';
import { copyText } from '@/lib/storage';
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
import { useWorkspace } from '@/lib/workspace';

export function CopyField({ value, label, wide = false }: { value?: string; label: string; wide?: boolean }) {
  if (!value) return null;
  return (
    <div className={wide ? 'config-code wide' : 'config-code'}>
      <code>{value}</code>
      <button
        type="button"
        className="icon-btn"
        aria-label={`Copy ${label}`}
        title={`Copy ${label}`}
        onClick={() => void copyText(value, 'Copied')}
      >
        <Copy size={15} />
      </button>
    </div>
  );
}

function usedLabel(value?: string) {
  const time = Date.parse(value ?? '');
  return Number.isFinite(time) && time > 0 ? `Last used ${timeAgo(time).toLowerCase()}` : 'Never used';
}

export function DeviceSettings() {
  const { systemAdmin, go } = useWorkspace();
  const [status, setStatus] = useState<WebDAVStatus | null>(null);
  const [credentials, setCredentials] = useState<WebDAVCredential[]>([]);
  const [error, setError] = useState('');
  const [adding, setAdding] = useState(false);
  const [label, setLabel] = useState('');
  const [readOnly, setReadOnly] = useState(false);
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState<WebDAVCreateResult | null>(null);
  const [removing, setRemoving] = useState<WebDAVCredential | null>(null);

  const load = useCallback(async () => {
    try {
      const [nextStatus, list] = await Promise.all([getWebDAVStatus(), listWebDAVCredentials()]);
      setStatus(nextStatus);
      setCredentials(list);
      setError('');
    } catch (failure) {
      setError(webdavApiError(failure, 'Could not load your devices.'));
    }
  }, []);

  useEffect(() => void load(), [load]);

  async function create(event: FormEvent) {
    event.preventDefault();
    if (busy || !label.trim()) return;
    setBusy(true);
    try {
      setCreated(await createWebDAVCredential({ label: label.trim(), read_only: readOnly }));
      setAdding(false);
      await load();
    } catch (failure) {
      toast.error(webdavApiError(failure, 'Could not create a device password.'));
    } finally {
      setBusy(false);
    }
  }

  async function remove(event: FormEvent) {
    event.preventDefault();
    if (busy || !removing?.id) return;
    setBusy(true);
    try {
      await deleteWebDAVCredential(removing.id);
      setCredentials((list) => list.filter((item) => item.id !== removing.id));
      toast.success(`${removing.label} is disconnected`);
      setRemoving(null);
    } catch (failure) {
      toast.error(webdavApiError(failure, 'Could not disconnect this device.'));
    } finally {
      setBusy(false);
    }
  }

  const files = status?.webdav_enabled ?? status?.enabled;
  const calendars = status?.calendar_enabled;

  return (
    <section>
      <ConfigTitle
        title="Devices"
        subtitle="Open your files and calendars in the apps on your computer and phone."
        action={
          status?.enabled && (
            <Button
              onClick={() => {
                setLabel('');
                setReadOnly(false);
                setAdding(true);
              }}
            >
              <Plus />
              Connect a device
            </Button>
          )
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
      {status && !status.enabled && (
        <ConfigAlert tone="note">
          Connecting devices is turned off for this workspace.
          {systemAdmin && (
            <Button variant="outline" size="sm" onClick={() => go('admin', 'general')}>
              Open admin panel
            </Button>
          )}
        </ConfigAlert>
      )}
      {status?.enabled && (
        <>
          {files && (
            <Row label="Files" hint="Add this address as a network drive or WebDAV server.">
              <CopyField value={status.url} label="file address" />
            </Row>
          )}
          {calendars && (
            <Row label="Calendars" hint="Add this address as a CalDAV account.">
              <CopyField value={status.caldav_url} label="calendar address" />
            </Row>
          )}
          <Row label="Username" hint="Sign in with this and a device password, not your Folio password.">
            <CopyField value={status.username} label="username" />
          </Row>

          <h3 className="config-section-label">Connected devices</h3>
          {credentials.map((credential) => (
            <div className="config-list-row" key={credential.id}>
              <Laptop size={20} />
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate font-[540]">{credential.label}</span>
                  {credential.read_only && <span className="config-tag">View only</span>}
                </div>
                <p>{usedLabel(credential.last_used_at)}</p>
              </div>
              <Button variant="outline" size="sm" onClick={() => setRemoving(credential)}>
                Disconnect
              </Button>
            </div>
          ))}
          {!credentials.length && (
            <p className="config-section-note py-4">
              None yet. Each device gets its own password, so you can disconnect one without affecting the others.
            </p>
          )}
        </>
      )}

      <Dialog open={adding} onOpenChange={(open) => !busy && setAdding(open)}>
        <FormDialog
          title="Connect a device"
          description="Creates a password that only this device uses."
          submit={busy ? 'Creating…' : 'Create password'}
          disabled={busy || !label.trim()}
          onSubmit={create}
        >
          <div className="field">
            <Label htmlFor="device-name">Device name</Label>
            <Input
              id="device-name"
              value={label}
              maxLength={80}
              placeholder="Work laptop"
              autoFocus
              onChange={(event) => setLabel(event.target.value)}
            />
          </div>
          <label className="flex items-center justify-between gap-4">
            <span>
              <span className="block font-[540]">View only</span>
              <span className="text-[13px] text-muted-foreground">The device cannot add, change or delete anything.</span>
            </span>
            <Switch aria-label="View only" checked={readOnly} onCheckedChange={setReadOnly} />
          </label>
        </FormDialog>
      </Dialog>

      <Dialog open={Boolean(created)} onOpenChange={(open) => !open && setCreated(null)}>
        {created && (
          <DialogContent className="sm:max-w-[480px]">
            <DialogHeader>
              <DialogTitle>Password for {created.label}</DialogTitle>
              <DialogDescription>Copy it now. For your security it is not shown again.</DialogDescription>
            </DialogHeader>
            <CopyField value={created.password} label="password" wide />
            <div className="grid gap-3">
              <div className="grid gap-1.5">
                <Label>Username</Label>
                <CopyField value={created.username} label="username" wide />
              </div>
              {files && (
                <div className="grid gap-1.5">
                  <Label>Address for files</Label>
                  <CopyField value={created.url} label="file address" wide />
                </div>
              )}
              {created.caldav_url && (
                <div className="grid gap-1.5">
                  <Label>Address for calendars</Label>
                  <CopyField value={created.caldav_url} label="calendar address" wide />
                </div>
              )}
            </div>
            {files && (
              <p className="text-[13px] leading-5 text-muted-foreground">
                On Windows choose Map network drive, on a Mac choose Go &gt; Connect to Server. Windows only connects to
                addresses that start with https.
              </p>
            )}
            <DialogFooter>
              <Button onClick={() => setCreated(null)}>Done</Button>
            </DialogFooter>
          </DialogContent>
        )}
      </Dialog>

      <Dialog open={Boolean(removing)} onOpenChange={(open) => !busy && !open && setRemoving(null)}>
        <FormDialog
          title={`Disconnect ${removing?.label ?? 'this device'}?`}
          description="Its password stops working right away. Files already copied to the device stay there."
          submit={busy ? 'Disconnecting…' : 'Disconnect'}
          disabled={busy}
          danger
          onSubmit={remove}
        />
      </Dialog>
    </section>
  );
}
