import { useEffect, useRef, useState, type ReactNode } from 'react';
import { AlertCircle, Check, Copy } from 'lucide-react';
import { copyText } from '@/lib/storage';
import { cn } from '@/utils/cn';

export interface Row {
  label: string;
  value: string | number | boolean;
  copy?: string;
  mono?: boolean;
  wide?: boolean;
}

export type RowInput = Row | null | false | undefined;

export function row(
  label: string,
  value: string | number | boolean | null | undefined,
  options?: Omit<Row, 'label' | 'value'>,
): Row | null {
  if (value === null || value === undefined) return null;
  if (typeof value === 'string' && value.trim() === '') return null;
  return { label, value, ...options };
}

export function validRows(rows: RowInput[]): Row[] {
  return rows.filter((entry): entry is Row => Boolean(entry));
}

export function joinParts(parts: Array<string | number | null | undefined | false>, separator = ' · '): string {
  return parts
    .filter((part) => part !== null && part !== undefined && part !== false && String(part).trim() !== '')
    .map(String)
    .join(separator);
}

function rowValue(value: Row['value']): string {
  if (typeof value === 'boolean') return value ? 'Yes' : 'No';
  return String(value);
}

export function CopyIconButton({
  value,
  label,
  className,
}: {
  value?: string | null;
  label: string;
  className?: string;
}) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  if (!value) return null;
  function copy() {
    void copyText(value ?? '', 'Copied to clipboard');
    setCopied(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setCopied(false), 1400);
  }
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={cn(
        'icon-btn size-6 shrink-0 text-muted-foreground/70 hover:text-foreground',
        className,
      )}
      onClick={(event) => {
        event.stopPropagation();
        copy();
      }}
    >
      {copied ? <Check size={13} className="text-emerald-600 dark:text-emerald-400" /> : <Copy size={13} />}
    </button>
  );
}

function DetailRow({ entry }: { entry: Row }) {
  const text = rowValue(entry.value);
  const copyValue = entry.copy ?? text;
  return (
    <div className={cn('grid min-w-0 gap-0.5', entry.wide && 'sm:col-span-2')}>
      <dt className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">{entry.label}</dt>
      <dd
        className={cn(
          'flex min-w-0 items-start gap-1 text-[13px] leading-5 text-foreground',
          entry.mono && 'font-mono text-[12px]',
        )}
      >
        <span
          className={cn(
            'min-w-0 flex-1 break-words select-text',
            entry.wide && 'whitespace-pre-wrap',
            entry.mono && 'break-all',
          )}
        >
          {text}
        </span>
        <CopyIconButton value={copyValue} label={`Copy ${entry.label}`} />
      </dd>
    </div>
  );
}

export function InfoCard({
  title,
  subtitle,
  rows,
  children,
  className,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  rows?: RowInput[];
  children?: ReactNode;
  className?: string;
}) {
  const visible = rows ? validRows(rows) : [];
  if (visible.length === 0 && !children) return null;
  return (
    <section className={cn('grid min-w-0 gap-3 rounded-xl border p-4', className)}>
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
        <h3 className="text-[14px] font-semibold">{title}</h3>
        {subtitle && <span className="text-[12px] text-muted-foreground">{subtitle}</span>}
      </div>
      {visible.length > 0 && (
        <dl className="grid min-w-0 gap-x-6 gap-y-2.5 sm:grid-cols-2">
          {visible.map((entry) => (
            <DetailRow key={entry.label} entry={entry} />
          ))}
        </dl>
      )}
      {children}
    </section>
  );
}

export function SectionError({ message }: { message?: string }) {
  if (!message) return null;
  return (
    <div className="flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[12px] leading-5 text-amber-800 dark:text-amber-200">
      <AlertCircle size={14} className="mt-0.5 shrink-0" />
      <span className="min-w-0 break-words">{message}</span>
    </div>
  );
}
