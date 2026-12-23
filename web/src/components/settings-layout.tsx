import { useEffect, useRef, type ReactNode } from 'react';
import { useWorkspace } from '@/lib/workspace';
import { pages } from '@/lib/navigation';
import { Button } from './ui/button';
import { Switch } from './ui/switch';
import { Choice } from './common';
import { HelpTip } from './help-tip';
import { cn } from '@/utils/cn';
import './settings-layout.css';

export function SettingsPage({
  sections,
  children,
  selected,
}: {
  sections: Record<string, string>;
  selected: string;
  children: ReactNode;
}) {
  const { page, go } = useWorkspace();
  const selectedLink = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const current = selectedLink.current;
    if (current?.parentElement)
      current.parentElement.scrollLeft = Math.max(
        0,
        current.offsetLeft + current.offsetWidth / 2 - current.parentElement.offsetWidth / 2,
      );
  }, [selected]);
  return (
    <div className="page config-page">
      <div className="page-heading">
        <h1>{pages[page]}</h1>
      </div>
      <nav className="settings-nav scrollbar-hidden" aria-label="Settings sections">
        {Object.entries(sections).map(([key, title]) => (
          <button
            key={key}
            ref={selected === key ? selectedLink : undefined}
            className={cn(selected === key && 'active')}
            aria-current={key === selected ? 'page' : undefined}
            onClick={() => go(page, key)}
          >
            {title}
          </button>
        ))}
      </nav>
      <div className="config-body">{children}</div>
    </div>
  );
}

export function ConfigTitle({ title, subtitle, action }: { title: string; subtitle: string; action?: ReactNode }) {
  return (
    <div className="config-title">
      <div>
        <h2>{title}</h2>
        <p>{subtitle}</p>
      </div>
      {action}
    </div>
  );
}

export function Row({ label, hint, children }: { label: string; hint: string; children: ReactNode }) {
  return (
    <div className="config-row">
      <div className="flex min-w-0 items-center gap-1.5">
        <div className="font-[560]">{label}</div>
        <HelpTip label={label}>{hint}</HelpTip>
      </div>
      {children}
    </div>
  );
}

export function ToggleRow({
  label,
  hint,
  value,
  change,
  disabled = false,
}: {
  label: string;
  hint: string;
  value: boolean;
  change: (next: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <Row label={label} hint={hint}>
      <Switch aria-label={label} checked={value} onCheckedChange={change} disabled={disabled} />
    </Row>
  );
}

type SelectProps = {
  value: string;
  change: (next: string) => void;
  options: (string | { value: string; label: string })[];
};
export function SelectRow({ label, hint, value, change, options }: SelectProps & { label: string; hint: string }) {
  return (
    <Row label={label} hint={hint}>
      <Choice className="config-select" value={value} label={label} options={options} onValueChange={change} />
    </Row>
  );
}

export function SaveRow({ reset, dirty, saving }: { reset: () => void; dirty: boolean; saving?: boolean }) {
  return (
    <div className="mt-8 flex items-center justify-end gap-3">
      {dirty && (
        <Button type="button" variant="ghost" disabled={saving} onClick={reset}>
          Discard
        </Button>
      )}
      <Button type="submit" disabled={!dirty || saving}>
        {saving ? 'Saving…' : 'Save changes'}
      </Button>
    </div>
  );
}
