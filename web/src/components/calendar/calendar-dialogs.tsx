import { useEffect, useState } from 'react';
import { CalendarCheck2, Check, FileUp, LockKeyhole, Search, UserPlus, X } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Choice } from '@/components/common';
import { Switch } from '@/components/ui/switch';
import {
  CALENDAR_PALETTE,
  calendarApiError,
  canWrite,
  createCalendar,
  createShare,
  deleteShare,
  importICS,
  listShares,
  localTimezone,
  searchShareCandidates,
  updateCalendar,
  updateShare,
  type CalendarItem,
  type ImportResult,
  type ShareCandidate,
  type ShareItem,
} from '@/lib/calendar';
import { cn } from '@/utils/cn';
import { TimezoneField } from './date-fields';

export function CalendarFormDialog({
  open,
  onOpenChange,
  calendar,
  onSaved,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  calendar?: CalendarItem | null;
  onSaved: () => void;
}) {
  const editing = Boolean(calendar);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [color, setColor] = useState(CALENDAR_PALETTE[0]);
  const [timezone, setTimezone] = useState(localTimezone());
  const [transparent, setTransparent] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open) return;
    setName(calendar?.name ?? '');
    setDescription(calendar?.description ?? '');
    setColor(calendar?.color ?? CALENDAR_PALETTE[Math.floor(Math.random() * CALENDAR_PALETTE.length)]);
    setTimezone(calendar?.timezone ?? localTimezone());
    setTransparent(calendar?.transparent ?? false);
    setSaving(false);
  }, [open, calendar]);

  async function save() {
    if (!name.trim()) {
      toast.error('Enter a calendar name.');
      return;
    }
    setSaving(true);
    try {
      if (editing && calendar) {
        await updateCalendar(calendar.id, { name: name.trim(), description, color, timezone, transparent });
        toast.success('Calendar updated');
      } else {
        await createCalendar({ name: name.trim(), description, color, timezone, transparent });
        toast.success('Calendar created');
      }
      onOpenChange(false);
      onSaved();
    } catch (error) {
      toast.error(calendarApiError(error, 'Could not save the calendar.'));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[460px]">
        <DialogHeader>
          <DialogTitle>{editing ? 'Edit calendar' : 'New calendar'}</DialogTitle>
          <DialogDescription>
            {editing ? 'Update the calendar details and color.' : 'Create a separate calendar for a part of your schedule.'}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-4 py-2">
          <div className="grid gap-2">
            <Label htmlFor="calendar-name">Name</Label>
            <Input
              id="calendar-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="Work, personal, family…"
              autoFocus
            />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="calendar-description">Description</Label>
            <Input
              id="calendar-description"
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder="Optional"
            />
          </div>
          <div className="grid gap-2">
            <Label>Color</Label>
            <div className="flex flex-wrap items-center gap-2">
              {CALENDAR_PALETTE.map((entry) => (
                <button
                  key={entry}
                  type="button"
                  aria-label={`Use color ${entry}`}
                  className={`calendar-color-swatch ${color.toLowerCase() === entry.toLowerCase() ? 'selected' : ''}`}
                  style={{ background: entry }}
                  onClick={() => setColor(entry)}
                >
                  {color.toLowerCase() === entry.toLowerCase() && <Check size={14} />}
                </button>
              ))}
              <input
                type="color"
                aria-label="Custom color"
                className="calendar-color-input"
                value={color}
                onChange={(event) => setColor(event.target.value)}
              />
            </div>
          </div>
          <div className="grid gap-2">
            <Label>Time zone</Label>
            <TimezoneField className="w-full" value={timezone} onChange={setTimezone} />
          </div>
          <div className="flex items-center justify-between gap-4 rounded-lg border border-border p-3">
            <div>
              <div className="font-medium">Show me as busy</div>
              <div className="mt-0.5 text-xs text-muted-foreground">Include events from this calendar in free/busy time.</div>
            </div>
            <Switch checked={!transparent} onCheckedChange={(checked) => setTransparent(!checked)} />
          </div>
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="button" disabled={saving} onClick={() => void save()}>
            {saving ? 'Saving…' : editing ? 'Save calendar' : 'Create calendar'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const ACCESS = [
  { value: 'viewer', label: 'Can view' },
  { value: 'editor', label: 'Can edit' },
];

function Initial({ name }: { name: string }) {
  return (
    <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-brand-light text-xs font-semibold text-brand-text">
      {name.slice(0, 1).toUpperCase()}
    </span>
  );
}

export function ShareCalendarDialog({
  open,
  onOpenChange,
  calendar,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  calendar: CalendarItem | null;
}) {
  const [shares, setShares] = useState<ShareItem[]>([]);
  const [candidates, setCandidates] = useState<ShareCandidate[]>([]);
  const [query, setQuery] = useState('');
  const [role, setRole] = useState('viewer');
  const [loading, setLoading] = useState(false);
  const [adding, setAdding] = useState(false);
  const [searching, setSearching] = useState(false);
  const term = query.trim();
  const isEmail = /^\S+@\S+\.\S+$/.test(term);

  useEffect(() => {
    if (!open || !calendar) return;
    setQuery('');
    setRole('viewer');
    setShares([]);
    setLoading(true);
    listShares(calendar.id)
      .then(setShares)
      .catch((error) => toast.error(calendarApiError(error, 'Could not load calendar sharing.')))
      .finally(() => setLoading(false));
  }, [open, calendar]);

  useEffect(() => {
    setCandidates([]);
    if (!open || !calendar || term.length < 2) return;
    let active = true;
    setSearching(true);
    const timer = window.setTimeout(() => {
      searchShareCandidates(calendar.id, term)
        .catch(() => [])
        .then((items) => {
          if (!active) return;
          setCandidates(items);
          setSearching(false);
        });
    }, 250);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [open, calendar, term]);

  async function addShare(email: string) {
    if (!calendar || adding) return;
    setAdding(true);
    try {
      const created = await createShare(calendar.id, email, role);
      setShares((current) => [...current, created].sort((a, b) => a.user_name.localeCompare(b.user_name)));
      setQuery('');
      toast.success(`Shared with ${created.user_name || created.user_email}`);
    } catch (error) {
      toast.error(calendarApiError(error, 'Could not share the calendar.'));
    } finally {
      setAdding(false);
    }
  }

  async function changeRole(share: ShareItem, nextRole: string) {
    if (!calendar) return;
    try {
      const updated = await updateShare(calendar.id, share.id, nextRole);
      setShares((current) => current.map((item) => (item.id === share.id ? updated : item)));
    } catch (error) {
      toast.error(calendarApiError(error, 'Could not update access.'));
    }
  }

  async function removeShare(share: ShareItem) {
    if (!calendar) return;
    try {
      await deleteShare(calendar.id, share.id);
      setShares((current) => current.filter((item) => item.id !== share.id));
      toast.success(`Removed ${share.user_name || share.user_email}`);
    } catch (error) {
      toast.error(calendarApiError(error, 'Could not remove access.'));
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[500px]">
        <DialogHeader>
          <DialogTitle>Share “{calendar?.name}”</DialogTitle>
          <DialogDescription>People you add see this calendar next to their own.</DialogDescription>
        </DialogHeader>
        <form
          className="grid gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            const match = candidates.length === 1 ? candidates[0].email : isEmail ? term : '';
            if (match) void addShare(match);
          }}
        >
          <div className="flex gap-2">
            <div className="relative min-w-0 flex-1">
              <Search size={15} className="absolute top-1/2 left-3 -translate-y-1/2 text-muted-foreground" />
              <Input
                className="pl-9"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Name or email"
                aria-label="Find people by name or email"
                autoFocus
              />
            </div>
            <Choice label="Access for new people" className="h-10! w-32" value={role} onValueChange={setRole} options={ACCESS} />
          </div>
          {term.length >= 2 && (
            <div className="max-h-52 overflow-y-auto rounded-lg border border-border p-1">
              {candidates.map((candidate) => (
                <button
                  type="button"
                  key={candidate.id}
                  disabled={adding}
                  className="flex w-full items-center gap-3 rounded-md px-2 py-2 text-left transition-colors hover:bg-accent"
                  onClick={() => void addShare(candidate.email)}
                >
                  <Initial name={candidate.name || candidate.email} />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{candidate.name || candidate.email}</span>
                    <span className="block truncate text-xs text-muted-foreground">{candidate.email}</span>
                  </span>
                  <UserPlus size={16} className="text-muted-foreground" />
                </button>
              ))}
              {!candidates.length && (
                <div className="flex items-center justify-between gap-3 p-2.5 text-[13px] text-muted-foreground">
                  {searching ? 'Searching…' : isEmail ? term : 'No one found. Try their full email.'}
                  {!searching && isEmail && (
                    <Button type="submit" size="sm" disabled={adding}>
                      Share
                    </Button>
                  )}
                </div>
              )}
            </div>
          )}
        </form>
        <div className="grid gap-1">
          <h3 className="text-[13px]!">People with access</h3>
          {loading ? (
            <p className="py-3 text-muted-foreground">Loading…</p>
          ) : !shares.length ? (
            <p className="flex items-center gap-2 py-3 text-muted-foreground">
              <LockKeyhole size={16} /> Only you can see this calendar.
            </p>
          ) : (
            shares.map((share) => (
              <div key={share.id} className="flex items-center gap-3 py-2">
                <Initial name={share.user_name || share.user_email} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">{share.user_name || share.user_email}</span>
                  <span className="block truncate text-xs text-muted-foreground">{share.user_email}</span>
                </span>
                <Choice
                  label={`Access for ${share.user_name}`}
                  className="w-28"
                  value={share.role}
                  onValueChange={(value) => void changeRole(share, value)}
                  options={ACCESS}
                />
                <button
                  type="button"
                  className="icon-btn"
                  aria-label={`Remove ${share.user_name}`}
                  onClick={() => void removeShare(share)}
                >
                  <X size={16} />
                </button>
              </div>
            ))
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}

export function ImportCalendarDialog({
  open,
  onOpenChange,
  calendars,
  initialFile,
  onImported,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  calendars: CalendarItem[];
  initialFile: File | null;
  onImported: () => void;
}) {
  const writable = calendars.filter(canWrite);
  const [calendarId, setCalendarId] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [dropping, setDropping] = useState(false);
  const [importing, setImporting] = useState(false);
  const [result, setResult] = useState<ImportResult | null>(null);
  const defaultId = writable.find((calendar) => calendar.is_default)?.id ?? writable[0]?.id ?? '';

  useEffect(() => {
    if (!open) return;
    setCalendarId(defaultId);
    setFile(initialFile);
    setResult(null);
    setDropping(false);
  }, [open, initialFile, defaultId]);

  async function runImport() {
    if (!file || !calendarId) return;
    setImporting(true);
    try {
      setResult(await importICS(calendarId, file));
      onImported();
    } catch (error) {
      toast.error(calendarApiError(error, 'Could not import the calendar file.'));
    } finally {
      setImporting(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[460px]">
        <DialogHeader>
          <DialogTitle>{result ? 'Import finished' : 'Import events'}</DialogTitle>
          <DialogDescription>
            {result
              ? `From ${file?.name}`
              : 'Google Calendar, Outlook and Apple Calendar can all export an .ics file.'}
          </DialogDescription>
        </DialogHeader>
        {result ? (
          <div className="grid gap-3">
            <p className="flex items-center gap-3 text-[15px] font-medium">
              <CalendarCheck2 size={22} className="text-brand-text" />
              {result.imported} event{result.imported === 1 ? '' : 's'} added
            </p>
            {result.skipped > 0 && (
              <p className="text-muted-foreground">{result.skipped} skipped because they are already in this calendar.</p>
            )}
            {result.errors.length > 0 && (
              <details className="text-[13px] text-destructive">
                <summary>{result.errors.length} could not be read</summary>
                <ul className="mt-2 max-h-32 space-y-1 overflow-y-auto">
                  {result.errors.map((error, index) => (
                    <li key={index} className="line-clamp-any">
                      {error}
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </div>
        ) : (
          <div className="grid gap-4">
            <label
              className={cn('import-drop', dropping && 'dropping')}
              onDragOver={(event) => {
                event.preventDefault();
                setDropping(true);
              }}
              onDragLeave={() => setDropping(false)}
              onDrop={(event) => {
                event.preventDefault();
                setDropping(false);
                setFile(event.dataTransfer.files[0] ?? file);
              }}
            >
              <input
                type="file"
                accept=".ics,text/calendar"
                className="sr-only"
                onChange={(event) => setFile(event.target.files?.[0] ?? null)}
              />
              <FileUp size={24} />
              <strong className="line-clamp-any">{file ? file.name : 'Choose a file or drop it here'}</strong>
              {file && <span>Choose a different file</span>}
            </label>
            <div className="grid gap-2">
              <Label>Add events to</Label>
              <Choice
                label="Destination calendar"
                value={calendarId}
                onValueChange={setCalendarId}
                options={writable.map((calendar) => ({ value: calendar.id, label: calendar.name }))}
              />
            </div>
          </div>
        )}
        <DialogFooter>
          {result ? (
            <Button type="button" onClick={() => onOpenChange(false)}>
              Done
            </Button>
          ) : (
            <>
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                Cancel
              </Button>
              <Button type="button" disabled={!file || !calendarId || importing} onClick={() => void runImport()}>
                {importing ? 'Importing…' : 'Import'}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
