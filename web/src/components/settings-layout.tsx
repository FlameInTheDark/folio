import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { useWorkspace } from '@/lib/workspace';
import { pages } from '@/lib/navigation';
import { Button } from './ui/button';
import { Input } from './ui/input';
import { Switch } from './ui/switch';
import { Choice } from './common';
import { cn } from '@/utils/cn';
import './settings-layout.css';

export type Sections = Record<string, { label: string; icon: LucideIcon }>;

export function SettingsPage({
  sections,
  children,
  selected,
  marked = [],
}: {
  sections: Sections;
  selected: string;
  children: ReactNode;
  /** Sections with unsaved changes. */
  marked?: string[];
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
      <div className="config-side">
        <h1>{pages[page]}</h1>
        <nav className="settings-nav scrollbar-hidden" aria-label={`${pages[page]} sections`}>
          {Object.entries(sections).map(([key, { label, icon: Icon }]) => (
            <button
              key={key}
              ref={selected === key ? selectedLink : undefined}
              className={cn(selected === key && 'active')}
              aria-current={key === selected ? 'page' : undefined}
              onClick={() => go(page, key)}
            >
              <Icon size={17} />
              {label}
              {marked.includes(key) && <span className="unsaved-dot" role="img" aria-label="Unsaved changes" />}
            </button>
          ))}
        </nav>
      </div>
      <div className="config-body">{children}</div>
    </div>
  );
}

export function ConfigTitle({ title, subtitle, action }: { title: string; subtitle?: string; action?: ReactNode }) {
  return (
    <div className="config-title">
      <div>
        <h2>{title}</h2>
        {subtitle && <p>{subtitle}</p>}
      </div>
      {action}
    </div>
  );
}

export function Row({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <div className="config-row">
      <div className="config-label">
        <div>{label}</div>
        {hint && <p>{hint}</p>}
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
  hint?: ReactNode;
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
export function SelectRow({ label, hint, value, change, options }: SelectProps & { label: string; hint?: ReactNode }) {
  return (
    <Row label={label} hint={hint}>
      <Choice className="config-select" value={value} label={label} options={options} onValueChange={change} />
    </Row>
  );
}

export function NumberRow({
  label,
  hint,
  value,
  min,
  max,
  step = 1,
  suffix,
  change,
}: {
  label: string;
  hint?: ReactNode;
  value: number;
  min: number;
  max: number;
  step?: number;
  suffix?: string;
  change: (value: number) => void;
}) {
  // Typing goes through states that are not numbers yet, such as an empty field, so the text is kept apart.
  const [text, setText] = useState(String(value));
  const parsed = Number(text);
  const invalid = !text.trim() || !Number.isFinite(parsed) || parsed < min || parsed > max;
  useEffect(() => {
    setText((current) => (Number(current) === value && current.trim() ? current : String(value)));
  }, [value]);
  return (
    <Row
      label={label}
      hint={
        invalid ? (
          <span className="text-destructive">
            Enter a number from {min.toLocaleString()} to {max.toLocaleString()}.
          </span>
        ) : (
          hint
        )
      }
    >
      <div className="config-number">
        <Input
          aria-label={label}
          aria-invalid={invalid}
          type="number"
          value={text}
          min={min}
          max={max}
          step={step}
          onChange={(event) => {
            setText(event.target.value);
            const next = Number(event.target.value);
            if (event.target.value.trim() && next >= min && next <= max) change(next);
          }}
          onBlur={() => invalid && setText(String(value))}
        />
        {suffix && <span>{suffix}</span>}
      </div>
    </Row>
  );
}

/** Stays in view while there is something to save. */
export function SaveBar({
  reset,
  save,
  saving,
  note,
}: {
  reset: () => void;
  /** Leave out inside a form, where the button submits it. */
  save?: () => void;
  saving?: boolean;
  note?: ReactNode;
}) {
  return (
    <div className="save-bar" role="region" aria-label="Unsaved changes">
      <p>{note || 'You have unsaved changes.'}</p>
      <Button type="button" variant="ghost" size="sm" disabled={saving} onClick={reset}>
        Discard
      </Button>
      <Button type={save ? 'button' : 'submit'} size="sm" disabled={saving} onClick={save}>
        {saving ? 'Saving…' : 'Save changes'}
      </Button>
    </div>
  );
}

export function ConfigAlert({ children, tone = 'error' }: { children: ReactNode; tone?: 'error' | 'note' }) {
  return (
    <div className={cn('config-alert', tone)} role={tone === 'error' ? 'alert' : undefined}>
      {children}
    </div>
  );
}
