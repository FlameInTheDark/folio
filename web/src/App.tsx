import { MotionConfig } from 'framer-motion';
import { Toaster } from 'sonner';
import { TooltipProvider } from '@/components/ui/tooltip';
import { AppShell } from '@/components/shell';
import { CalendarReminders } from '@/components/calendar/reminders';
import { DriveDialogs } from '@/components/drive-dialogs';
import { Logo } from '@/components/graphics';
import { Drive } from '@/pages/drive';
import { CalendarPage } from '@/pages/calendar';
import { AIPage } from '@/pages/ai';
import { Login } from '@/pages/login';
import { Register } from '@/pages/register';
import { VerifyEmail } from '@/pages/verification';
import { UserSettings } from '@/pages/settings';
import { AdminPanel } from '@/pages/admin';
import { SharedLinkPage } from '@/pages/share-link';
import { DocumentEditorPage } from '@/pages/editor';
import { WorkspaceProvider, useWorkspace } from '@/lib/workspace';

function Screen() {
  const { page, mfaRequired } = useWorkspace();
  if (mfaRequired) return <UserSettings />;
  switch (page) {
    case 'calendar':
      return <CalendarPage />;
    case 'ai':
      return <AIPage />;
    case 'settings':
      return <UserSettings />;
    case 'admin':
      return <AdminPanel />;
    default:
      return <Drive />;
  }
}

function Workspace() {
  const { dark, publicView, authStatus, page } = useWorkspace();
  return (
    <>
      {page === 'editor' ? (
        <DocumentEditorPage />
      ) : page === 'share' ? (
        <SharedLinkPage />
      ) : authStatus === 'loading' ? (
        <main className="grid min-h-dvh place-items-center bg-background" aria-busy="true">
          <div className="flex flex-col items-center gap-4 text-muted-foreground">
            <Logo />
            <div className="flex items-center gap-2 text-sm">
              <span className="size-4 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-foreground" />
              Checking your session…
            </div>
          </div>
        </main>
      ) : publicView ? (
        page === 'verification' ? (
          <VerifyEmail />
        ) : page === 'register' || page === 'registration' ? (
          <Register />
        ) : (
          <Login />
        )
      ) : (
        <>
          <AppShell>
            <Screen />
          </AppShell>
          <DriveDialogs />
          <CalendarReminders />
        </>
      )}
      {/* On the AI page the bottom is where people type. */}
      <Toaster
        theme={dark ? 'dark' : 'light'}
        position={page === 'ai' ? 'top-center' : 'bottom-center'}
        offset={page === 'ai' ? 88 : undefined}
        mobileOffset={page === 'ai' ? { top: 76 } : undefined}
        closeButton
      />
    </>
  );
}

export default function App() {
  return (
    <MotionConfig reducedMotion="user">
      <TooltipProvider delayDuration={300}>
        <WorkspaceProvider>
          <Workspace />
        </WorkspaceProvider>
      </TooltipProvider>
    </MotionConfig>
  );
}
