import { useMemo, type ReactNode } from 'react';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover';
import { cn } from '@/utils/cn';

/**
 * A popover placed beside a rectangle instead of an element: calendar events are
 * re-created whenever data refreshes, which would leave an element anchor dangling.
 */
export function AnchoredPopover({
  open,
  onClose,
  anchor,
  side = 'right',
  label,
  className,
  autoFocusContent = false,
  children,
}: {
  open: boolean;
  onClose: () => void;
  anchor: DOMRect | null;
  side?: 'right' | 'bottom';
  label: string;
  className?: string;
  autoFocusContent?: boolean;
  children: ReactNode;
}) {
  const virtualRef = useMemo(
    () => ({ current: { getBoundingClientRect: () => anchor ?? new DOMRect(innerWidth / 2, innerHeight / 3, 0, 0) } }),
    [anchor],
  );
  return (
    <Popover open={open} onOpenChange={(next) => !next && onClose()}>
      <PopoverAnchor virtualRef={virtualRef} />
      <PopoverContent
        side={side}
        align="start"
        sideOffset={8}
        collisionPadding={12}
        aria-label={label}
        className={cn('w-[min(380px,calc(100vw-24px))] p-0', className)}
        onOpenAutoFocus={(event) => {
          if (!autoFocusContent) return;
          event.preventDefault();
          (event.currentTarget as HTMLElement).focus();
        }}
      >
        {children}
      </PopoverContent>
    </Popover>
  );
}
