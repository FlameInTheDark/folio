import { type ReactNode, type FormEventHandler } from 'react';
import { Button } from './ui/button';
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';

export function FormDialog({
  title,
  description,
  submit,
  onSubmit,
  disabled,
  danger,
  children,
}: {
  title: string;
  description?: ReactNode;
  submit: string;
  onSubmit: FormEventHandler<HTMLFormElement>;
  disabled?: boolean;
  danger?: boolean;
  children?: ReactNode;
}) {
  return (
    <DialogContent className="sm:max-w-[460px]" {...(!description && { 'aria-describedby': undefined })}>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        {description && (
          <DialogDescription className="line-clamp-any leading-relaxed">{description}</DialogDescription>
        )}
      </DialogHeader>
      <form className="grid min-w-0 gap-5 pt-1" onSubmit={onSubmit}>
        {children}
        <DialogFooter className="mt-1 flex-row justify-end gap-2">
          <DialogClose asChild>
            <Button type="button" variant="outline">
              Cancel
            </Button>
          </DialogClose>
          <Button disabled={disabled} type="submit" variant={danger ? 'destructive' : 'default'}>
            {submit}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  );
}
