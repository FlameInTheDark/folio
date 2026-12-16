import type { ReactNode } from 'react';
import { type LucideIcon } from 'lucide-react';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select';
import { cn } from '@/utils/cn';

export function Choice({
  value,
  onValueChange,
  options,
  label,
  className,
  disabled = false,
}: {
  value: string;
  onValueChange: (value: string) => void;
  label: string;
  options: (string | { label: string; value: string })[];
  className?: string;
  disabled?: boolean;
}) {
  return (
    <Select value={value} onValueChange={onValueChange} disabled={disabled}>
      <SelectTrigger aria-label={label} className={cn('w-full shadow-none', className)}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent position="popper">
        {options.map((entry) => {
          const option = typeof entry === 'string' ? { value: entry, label: entry } : entry;
          return (
            <SelectItem value={option.value} key={option.value}>
              {option.label}
            </SelectItem>
          );
        })}
      </SelectContent>
    </Select>
  );
}

export function Empty({
  icon: Icon,
  title,
  message,
  children,
}: {
  icon: LucideIcon;
  title: string;
  message?: string;
  children?: ReactNode;
}) {
  return (
    <div className="mx-auto flex max-w-sm flex-col items-center gap-2 px-4 py-14 text-center">
      <Icon size={36} className="mb-3 text-muted-foreground/70" />
      <h3>{title}</h3>
      {message && <p className="text-muted-foreground">{message}</p>}
      {children}
    </div>
  );
}
