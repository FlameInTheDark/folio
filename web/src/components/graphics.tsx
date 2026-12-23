import { useId, type CSSProperties } from 'react';
import {
  Archive,
  AudioLines,
  BookImage,
  BriefcaseBusiness,
  Camera,
  ChartNoAxesCombined,
  FileText,
  Folder,
  Heart,
  Shapes,
} from 'lucide-react';
import { category, colors, extension, type FolderColor, type Item } from '@/lib/files';
import { avatarImageSrc } from '@/lib/avatar';
import { type Person } from '@/lib/sample';
import { cn } from '@/utils/cn';

export function Logo({ small = false }: { small?: boolean }) {
  return (
    <span className="inline-flex items-center gap-2.5">
      <img src="/folio.svg" width={35} height={35} alt={small ? 'Folio' : ''} />
      {!small && <span className="text-[27px] leading-8 font-[680] tracking-[-.055em]">Folio</span>}
    </span>
  );
}

export function Portrait({ person, className }: { person: Person; className?: string }) {
  const avatar = avatarImageSrc(person.avatar);
  const initials = person.name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((part) => part[0])
    .join('');
  return (
    <span
      className={cn(
        'inline-flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-full bg-brand-light text-xs font-semibold text-brand-text ring-1 ring-black/5 ring-inset',
        className,
      )}
    >
      {avatar ? <img src={avatar} className="size-full object-cover" alt="" /> : initials.toUpperCase()}
    </span>
  );
}

export const folderIcons = {
  portfolio: BriefcaseBusiness,
  design: Shapes,
  camera: Camera,
  papers: FileText,
  chart: ChartNoAxesCombined,
  heart: Heart,
  folder: Folder,
};

export const folderVars = (color: FolderColor): CSSProperties =>
  ({
    '--tab': colors[color].tab,
    '--light': colors[color].light,
    '--shade': colors[color].shade,
    '--folder-ink': colors[color].ink,
  }) as CSSProperties;

export function MiniFolder({ color, size = 20 }: { color: FolderColor; size?: number }) {
  const gradient = useId();
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} style={folderVars(color)} fill="none" aria-hidden="true">
      <defs>
        <linearGradient id={gradient} x1=".2" y1="0" x2=".22" y2="1">
          <stop stopColor="var(--shade)" />
          <stop offset="1" stopColor="var(--tab)" />
        </linearGradient>
      </defs>
      <path
        d="M1 6a3 3 0 0 1 3-3h4.7c1 0 1.4.2 2 .8l1 1c.55.55 1 .7 2 .7H20a3 3 0 0 1 3 3v8H1Z"
        fill="var(--tab)"
      />
      <path
        d="M1 9.6C1 8.2 2.2 7 3.7 7h16.6C21.8 7 23 8.2 23 9.6v8.1a3 3 0 0 1-3 3H4a3 3 0 0 1-3-3Z"
        fill={`url(#${gradient})`}
        stroke="var(--tab)"
        strokeWidth=".3"
      />
    </svg>
  );
}

export function FileIcon({ item, size = 26 }: { item: Item; size?: number }) {
  const type = category(item);
  if (item.color) return <MiniFolder color={item.color} size={size} />;
  if (extension(item.name) === 'fig') {
    return (
      <svg width={size} height={size} viewBox="0 0 26 26" fill="none" aria-hidden="true">
        <path d="M13 1H9a4 4 0 0 0 0 8h4Z" fill="#f24e1e" />
        <path d="M13 1h4a4 4 0 0 1 0 8h-4Z" fill="#ff7262" />
        <path d="M13 9H9a4 4 0 1 0 0 8h4Z" fill="#a259ff" />
        <circle cx="17" cy="13" r="4" fill="#1abcfe" />
        <path d="M13 17H9a4 4 0 1 0 4 4Z" fill="#0acf83" />
      </svg>
    );
  }
  const hues = {
    Image: '#388cf7',
    Video: '#9566e9',
    Audio: '#db569d',
    PDF: '#f44c48',
    Spreadsheet: '#21a268',
    Presentation: '#f97431',
    Document: '#417ef5',
    Archive: '#e8a02e',
    Other: '#868c9c',
    Design: '#e4549a',
    Folder: '',
  };
  const letters = type === 'Spreadsheet' ? 'X' : type === 'Presentation' ? 'P' : 'W';
  const office = ['doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx', 'odt', 'ods', 'odp'].includes(extension(item.name));
  const Glyph =
    type === 'Archive' ? Archive : type === 'Audio' ? AudioLines : type === 'Design' ? BookImage : null;
  return (
    <svg width={size} height={size} viewBox="0 0 26 28" fill="none" className="shrink-0" aria-hidden="true">
      <path
        d="M3 3.8A2.8 2.8 0 0 1 5.8 1h9.8q1.1 0 2 .9l4.5 4.5q.9.9.9 2v15.8a2.8 2.8 0 0 1-2.8 2.8H5.8A2.8 2.8 0 0 1 3 24.2Z"
        fill={hues[type]}
      />
      <path
        d="M16 1a2.7 2.7 0 0 1 1.6.9l4.5 4.5A3 3 0 0 1 23 8h-4.6A2.4 2.4 0 0 1 16 5.6Z"
        fill="white"
        opacity=".48"
      />
      {type === 'PDF' ? (
        <text x="13" y="20" textAnchor="middle" fill="white" fontWeight="780" fontSize="8.1" letterSpacing="-.42">
          PDF
        </text>
      ) : type === 'Image' ? (
        <g fill="white">
          <circle cx="10" cy="13" r="2" />
          <path d="M6 21l3.4-4.6 2.4 2.4 3.6-5 4.6 7.2Z" />
        </g>
      ) : type === 'Video' ? (
        <path fill="white" d="M10 12c0-.7.8-1.1 1.4-.7l6.3 4.1c.5.4.5 1.1 0 1.5l-6.3 4.05c-.6.4-1.4 0-1.4-.7Z" />
      ) : office ? (
        <text x="13" y="21.5" textAnchor="middle" fill="white" fontWeight="750" fontSize="14">
          {letters}
        </text>
      ) : Glyph ? (
        <Glyph color="white" size={14} x={6} y={9.5} />
      ) : (
        <path d="M8 12h10M8 16h10M8 20h6" stroke="white" strokeWidth="1.8" strokeLinecap="round" />
      )}
    </svg>
  );
}
