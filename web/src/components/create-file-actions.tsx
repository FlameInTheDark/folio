import type { LucideIcon } from 'lucide-react';
import { ChevronDown, FilePlus, FileSpreadsheet, FileText, Presentation } from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { CreateFileFormat } from '@/lib/files';
import { useWorkspace } from '@/lib/workspace';

export interface CreateFileOption {
  format: CreateFileFormat;
  label: string;
  menuLabel: string;
  icon: LucideIcon;
}

export const textFileOption: CreateFileOption = {
  format: 'text',
  label: 'Text file',
  menuLabel: 'Text file...',
  icon: FileText,
};

export const officeFileOptions: CreateFileOption[] = [
  { format: 'docx', label: 'Word document', menuLabel: 'Word document (.docx)', icon: FileText },
  { format: 'xlsx', label: 'Spreadsheet', menuLabel: 'Spreadsheet (.xlsx)', icon: FileSpreadsheet },
  { format: 'pptx', label: 'Presentation', menuLabel: 'Presentation (.pptx)', icon: Presentation },
  { format: 'odt', label: 'OpenDocument text', menuLabel: 'OpenDocument text (.odt)', icon: FileText },
  { format: 'ods', label: 'OpenDocument spreadsheet', menuLabel: 'OpenDocument spreadsheet (.ods)', icon: FileSpreadsheet },
  { format: 'odp', label: 'OpenDocument presentation', menuLabel: 'OpenDocument presentation (.odp)', icon: Presentation },
];

export function createFileOption(format: CreateFileFormat): CreateFileOption {
  if (format === 'text') return textFileOption;
  return officeFileOptions.find((option) => option.format === format) ?? textFileOption;
}

export function CreateFileButton({ parentId }: { parentId?: string }) {
  const { setModal } = useWorkspace();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" aria-label="New file">
          <FilePlus className="size-[17px]" />
          <span className="max-[430px]:hidden">New file</span>
          <ChevronDown className="size-3.5 opacity-60" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" sideOffset={6} onCloseAutoFocus={(event) => event.preventDefault()}>
        <DropdownMenuItem
          onSelect={() => setModal({ kind: 'create-file', format: 'text', parentId })}
        >
          <FileText />
          {textFileOption.menuLabel}
        </DropdownMenuItem>
        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            <FilePlus />
            Office document
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent>
            {officeFileOptions.map((option) => (
              <DropdownMenuItem
                key={option.format}
                onSelect={() => setModal({ kind: 'create-file', format: option.format, parentId })}
              >
                <option.icon />
                {option.menuLabel}
              </DropdownMenuItem>
            ))}
          </DropdownMenuSubContent>
        </DropdownMenuSub>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
