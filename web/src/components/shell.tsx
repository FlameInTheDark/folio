import { useState, type ReactNode } from 'react';
import { motion } from 'framer-motion';
import {
  Bell,
  BellOff,
  CalendarDays,
  CheckCheck,
  ChevronDown,
  Clock3,
  Cloud,
  Command,
  FolderClosed,
  HardDrive,
  LogOut,
  Menu,
  PanelLeft,
  PinOff,
  Plus,
  Search,
  Settings,
  ShieldCheck,
  Sparkles,
  Star,
  Trash2,
  UserRound,
  UsersRound,
  type LucideIcon,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Logo, MiniFolder, Portrait } from './graphics';
import { FileContextMenu } from './file-menu';
import { cn } from '@/utils/cn';
import { humanSize, timeAgo } from '@/lib/files';
import { pages, type Page } from '@/lib/navigation';
import { useWorkspace } from '@/lib/workspace';
import './shell.css';

const mainNav: [Page, LucideIcon][] = [
  ['files', FolderClosed],
  ['calendar', CalendarDays],
  ['ai', Sparkles],
  ['recent', Clock3],
  ['starred', Star],
  ['shared', UsersRound],
  ['trash', Trash2],
];
const toolsNav: [Page, LucideIcon][] = [
  ['settings', Settings],
  ['admin', ShieldCheck],
];

function Hint({ children, label, show }: { children: ReactNode; label: string; show: boolean }) {
  if (!show) return children;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side="right">{label}</TooltipContent>
    </Tooltip>
  );
}

export function StorageMeter({ detailed = false }: { detailed?: boolean }) {
  const { usage, capacity, statusPercent } = useWorkspace();
  return (
    <div className="storage-meter">
      <div className="flex items-center justify-between gap-2 font-[545] text-foreground">
        <span className="flex items-center gap-2.5">
          <Cloud size={19} />
          Storage
        </span>
        <span className="text-[13px] text-muted-foreground">{statusPercent}%</span>
      </div>
      <div
        className={cn('storage-bar', detailed && 'h-6!')}
        role="meter"
        aria-label="Storage used"
        aria-valuenow={statusPercent}
        aria-valuemin={0}
        aria-valuemax={100}
      >
        <motion.div
          initial={{ scaleX: 0 }}
          animate={{ scaleX: 1 }}
          transition={{ duration: 0.6, ease: 'easeOut' }}
          style={{ width: `${statusPercent}%` }}
        />
      </div>
      <div className="text-[13px] text-muted-foreground">
        <span className="font-medium text-ink">{humanSize(usage)}</span> of {humanSize(capacity)} used
      </div>
    </div>
  );
}

function Sidebar({ mobile = false }: { mobile?: boolean }) {
  const { page, currentFolder, go, active, collapsed, setCollapsed, setDrawer, setModal, toggle, admin, systemAdmin } =
    useWorkspace();
  const mini = !mobile && collapsed;
  const pinned = active.filter((i) => i.color && i.pinned);

  function link([dest, Icon]: [Page, LucideIcon]) {
    const selected =
      dest === page || (dest === 'files' && (page === 'folders' || (page === 'folder' && !currentFolder?.pinned)));
    return (
      <Hint key={dest} show={mini} label={pages[dest]}>
        <button
          className={cn('rail-link', selected && 'selected')}
          aria-label={pages[dest]}
          aria-current={selected ? 'page' : undefined}
          onClick={() => go(dest)}
        >
          {selected && (
            <motion.span
              className="rail-indicator"
              layoutId={mobile ? 'drawer-current' : 'rail-current'}
              transition={{ type: 'spring', stiffness: 450, damping: 38 }}
            />
          )}
          <Icon className={cn('relative', dest === 'files' && selected && 'folder-active')} size={19} />
          {!mini && <span className="relative">{pages[dest]}</span>}
        </button>
      </Hint>
    );
  }

  return (
    <div className={cn('rail', mini && 'rail-compact')}>
      <div className="rail-brand">
        {!mini && (
          <button onClick={() => go('files')} className="flex" aria-label="Folio home">
            <Logo />
          </button>
        )}
        <button
          className="icon-btn"
          onClick={() => (mobile ? setDrawer(false) : setCollapsed(!collapsed))}
          aria-label={mini ? 'Expand sidebar' : 'Collapse sidebar'}
        >
          <PanelLeft size={18} />
        </button>
      </div>
      <div className="rail-body scrollbar-hidden">
        <nav className="rail-group" aria-label="Workspace">
          {mainNav
            .filter(([dest]) => (dest !== 'ai' || admin.ai) && (dest !== 'calendar' || admin.calendar))
            .map(link)}
        </nav>
        <div className="rail-rule" />
        <div className="rail-group">
          <div className="rail-pinned-title">
            {!mini && <span>Pinned folders</span>}
            <Hint label="Pin a folder" show={mini}>
              <button
                className="icon-btn size-6"
                aria-label="Pin a folder"
                onClick={() => {
                  setDrawer(false);
                  setModal({ kind: 'pin' });
                }}
              >
                <Plus size={17} />
              </button>
            </Hint>
          </div>
          {pinned.map((folder) => (
            <FileContextMenu item={folder} key={folder.id}>
              <div className="relative">
                <Hint label={folder.name} show={mini}>
                  <button
                    className={cn(
                      'rail-link pin-link',
                      currentFolder?.id === folder.id && 'bg-accent text-foreground!',
                    )}
                    onClick={() => go('folder', folder.id)}
                    aria-label={folder.name}
                  >
                    <MiniFolder color={folder.color!} size={19} />
                    {!mini && <span className="truncate">{folder.name}</span>}
                  </button>
                </Hint>
                {!mini && (
                  <button
                    className="icon-btn unpin-action"
                    onClick={() => toggle(folder, 'pinned')}
                    aria-label={`Unpin ${folder.name}`}
                  >
                    <PinOff size={14} />
                  </button>
                )}
              </div>
            </FileContextMenu>
          ))}
          {!mini && !pinned.length && (
            <button
              className="text-btn my-2 ml-3 text-[13px]"
              onClick={() => {
                setDrawer(false);
                setModal({ kind: 'pin' });
              }}
            >
              Choose a folder
            </button>
          )}
        </div>
        <nav className="rail-group mt-auto pt-7" aria-label="Management">
          {toolsNav.filter(([dest]) => dest !== 'admin' || systemAdmin).map(link)}
        </nav>
        <div className="rail-rule bottom-rule" />
        {mini ? (
          <Hint show label="Storage">
            <button className="rail-link" aria-label="Storage" onClick={() => go('settings', 'storage')}>
              <HardDrive size={19} />
            </button>
          </Hint>
        ) : (
          <button className="rail-storage" onClick={() => go('settings', 'storage')}>
            <span className="sr-only">Manage </span>
            <StorageMeter />
          </button>
        )}
      </div>
    </div>
  );
}

function Notifications() {
  const [show, setShow] = useState(false);
  const { notifications, openNotification, markAllNotificationsRead, clearNotifications, go } = useWorkspace();
  const messages = notifications;
  const unread = messages.some((m) => !m.read_at);
  return (
    <Popover open={show} onOpenChange={setShow}>
      <PopoverTrigger asChild>
        <button aria-label="Notifications" className="icon-btn relative size-9 text-ink">
          <Bell size={21} />
          {unread && (
            <span className="absolute top-1.5 right-[6px] size-2.5 rounded-full border-2 border-background bg-primary" />
          )}
        </button>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        sideOffset={12}
        collisionPadding={12}
        className="w-[min(370px,calc(100vw-24px))] p-0"
      >
        <div className="flex items-center justify-between gap-2 p-4">
          <h3>Notifications</h3>
          {messages.length > 0 && (
            <div className="flex items-center gap-3">
              {unread && (
                <button className="text-btn text-xs" onClick={() => void markAllNotificationsRead()}>
                  <CheckCheck size={15} />
                  Mark all read
                </button>
              )}
              <button className="text-btn text-xs" onClick={() => void clearNotifications()}>
                <Trash2 size={14} />
                Clear all
              </button>
            </div>
          )}
        </div>
        <div className="max-h-[50vh] overflow-y-auto border-y">
          {!messages.length && (
            <div className="grid justify-items-center gap-3 p-8 text-muted-foreground">
              <BellOff />
              All caught up
            </div>
          )}
          {messages.map((msg) => {
            const when = Date.parse(msg.created_at);
            return (
              <button
                key={msg.id}
                className="flex w-full items-start gap-3 p-4 text-left transition-colors hover:bg-muted"
                onClick={() => {
                  setShow(false);
                  void openNotification(msg);
                }}
              >
                <span className={cn('mt-1.5 size-2 shrink-0 rounded-full', msg.read_at ? 'bg-input' : 'bg-primary')} />
                <span className="min-w-0">
                  <span className="line-clamp-any block text-[13px] font-medium">{msg.title}</span>
                  {msg.body && <span className="mt-0.5 block text-xs text-muted-foreground">{msg.body}</span>}
                  <span className="mt-1 block text-xs text-muted-foreground">
                    {Number.isFinite(when) ? timeAgo(when) : ''}
                  </span>
                </span>
              </button>
            );
          })}
        </div>
        <button
          className="text-btn w-full justify-center p-3.5 text-[13px]"
          onClick={() => {
            setShow(false);
            go('settings', 'notifications');
          }}
        >
          <Settings size={15} />
          Notification settings
        </button>
      </PopoverContent>
    </Popover>
  );
}

function ProfileMenu() {
  const { go, currentUser, signOut, systemAdmin } = useWorkspace();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button className="profile-button" aria-label={`Account menu for ${currentUser.name}`}>
          <Portrait person={currentUser} className="size-8 sm:size-[36px]" />
          <span className="hidden max-w-[150px] truncate font-[545] lg:inline">{currentUser.name}</span>
          <ChevronDown size={16} className="hidden text-muted-foreground sm:block" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" sideOffset={12} className="w-60">
        <div className="px-3 py-2.5">
          <div className="truncate font-semibold">{currentUser.name}</div>
          <div className="mt-0.5 truncate text-[13px] text-muted-foreground">{currentUser.email}</div>
        </div>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => go('settings', 'profile')}>
          <UserRound />
          My profile
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => go('settings', 'preferences')}>
          <Settings />
          Preferences
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => go('settings', 'storage')}>
          <Cloud />
          Manage storage
        </DropdownMenuItem>
        {systemAdmin && (
          <DropdownMenuItem onSelect={() => go('admin')}>
            <ShieldCheck />
            Admin panel
          </DropdownMenuItem>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive" onSelect={signOut}>
          <LogOut />
          Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Topbar() {
  const { setDrawer, setModal, go, admin } = useWorkspace();
  return (
    <header className="topbar">
      <button className="icon-btn open-menu" aria-label="Open navigation" onClick={() => setDrawer(true)}>
        <Menu size={21} />
      </button>
      <button className="mobile-logo" onClick={() => go('files')} aria-label="Folio home">
        <Logo />
      </button>
      <button
        className="global-search"
        onClick={() => setModal({ kind: 'search' })}
        aria-keyshortcuts="Control+K Meta+K"
      >
        <Search size={18} />
        <span className="min-w-0 flex-1 truncate text-left max-sm:sr-only">Search files and folders</span>
        <kbd aria-hidden="true" className="hidden sm:inline-flex">
          <Command size={12} />K
        </kbd>
      </button>
      <div className="topbar-controls">
        {admin.ai && (
          <Button variant="ghost" className="ask-ai h-9" aria-label="Ask AI" onClick={() => go('ai', 'chat')}>
            <img src="/media/spark.png" width={20} height={20} alt="" />
            <span className="hidden sm:block">Ask AI</span>
          </Button>
        )}
        <Notifications />
        <div className="h-6 w-px bg-border max-sm:hidden" />
        <ProfileMenu />
      </div>
    </header>
  );
}

/** Pages that manage their own sections: remounting them would drop drafts and running answers. */
const steadyPages: Page[] = ['ai', 'settings', 'admin'];

export function AppShell({ children }: { children: ReactNode }) {
  const { page, route, collapsed, drawer, setDrawer } = useWorkspace();
  return (
    <div className={cn('app-shell', collapsed && 'compact')}>
      <aside className="desktop-sidebar">
        <Sidebar />
      </aside>
      <Sheet open={drawer} onOpenChange={setDrawer}>
        <SheetContent
          side="left"
          className="w-[min(300px,90vw)] gap-0"
          showCloseButton={false}
          aria-describedby={undefined}
        >
          <SheetTitle className="sr-only">Navigation</SheetTitle>
          <Sidebar mobile />
        </SheetContent>
      </Sheet>
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <Topbar />
        <main className="min-h-0 flex-1 overflow-y-auto" id="workspace">
          <motion.div
            className="h-full"
            key={steadyPages.includes(page) ? page : route}
            initial={{ opacity: 0, y: 5 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.24, ease: 'easeOut' }}
          >
            {children}
          </motion.div>
        </main>
      </div>
    </div>
  );
}
