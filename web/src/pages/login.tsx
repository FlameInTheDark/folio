import { useEffect, useRef, useState, type FormEvent } from 'react';
import { motion } from 'framer-motion';
import { ArrowLeft, ArrowRight, Eye, EyeOff, LockKeyhole, MailCheck } from 'lucide-react';
import type { LoginFlow, RecoveryFlow, Session } from '@ory/client-fetch';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Input } from '@/components/ui/input';
import { Logo } from '@/components/graphics';
import {
  requestRecoveryCode,
  startLoginFlow,
  startRecoveryFlow,
  submitPassword,
  submitRecoveryCode,
  submitTotp,
  type LoginSubmitResult,
  type RecoverySubmitResult,
} from '@/lib/auth';
import { useWorkspace } from '@/lib/workspace';

type View = 'login' | 'recovery' | 'code' | 'sent';
type PendingAction = 'login' | 'code' | 'recovery' | 'verify' | 'resend';

const copy: Record<View, [string, string]> = {
  login: ['Welcome back', 'Sign in to your Folio workspace.'],
  recovery: ['Reset your password', 'Enter the email address you use for Folio.'],
  code: ['Verify your identity', 'Enter the six-digit code from your authenticator app.'],
  sent: ['Check your inbox', 'Enter the recovery code we sent to your email address.'],
};

export function Login() {
  const { authStatus, establishSession, refreshSession, signOut, go, page, section, query } = useWorkspace();
  const [view, setView] = useState<View>(authStatus === 'aal2' ? 'code' : 'login');
  const [loginFlow, setLoginFlow] = useState<LoginFlow | null>(null);
  const [recoveryFlow, setRecoveryFlow] = useState<RecoveryFlow | null>(null);
  const [email, setEmail] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [starting, setStarting] = useState(false);
  const [pendingAction, setPendingAction] = useState<PendingAction | null>(null);
  const [error, setError] = useState<string | null>(null);
  const started = useRef(false);
  const pendingSettingsFlow = useRef<string | null>(null);
  const busy = starting || pendingAction !== null;
  const [title, defaultSubtitle] = copy[view];
  const subtitle =
    view === 'sent' && email.trim()
      ? `Enter the recovery code we sent to ${email.trim()}.`
      : defaultSubtitle;
  const login = view === 'login';
  const flowReady = view === 'login' || view === 'code' ? loginFlow !== null : recoveryFlow !== null;

  function completeSignIn(next: Session) {
    const flowId = pendingSettingsFlow.current;
    pendingSettingsFlow.current = null;
    const pathDestination =
      page !== 'login' && page !== 'register' && page !== 'registration' && page !== 'verification'
        ? { page, section, params: Object.fromEntries(query.entries()) }
        : undefined;
    establishSession(
      next,
      flowId ? { page: 'settings', section: 'security', settingsFlowId: flowId } : pathDestination,
    );
  }

  async function startSecondFactor(notice?: string) {
    const result = await startLoginFlow('aal2');
    if (result.kind === 'flow') {
      setLoginFlow(result.flow);
      setView('code');
      setError(notice ?? null);
      return;
    }
    if (result.kind === 'authenticated') {
      completeSignIn(result.session);
      return;
    }
    if (result.kind === 'aal2-required') {
      const state = await refreshSession();
      if (state.status === 'authenticated') completeSignIn(state.session);
      else setError(notice ?? 'Two-step verification could not be started. Please reload the page.');
      return;
    }
    const restarted = await startLoginFlow('aal1');
    if (restarted.kind === 'flow') {
      setLoginFlow(restarted.flow);
      setView('login');
      setError('Your sign-in session expired. Please sign in again.');
    } else if (restarted.kind === 'authenticated') {
      completeSignIn(restarted.session);
    } else {
      setError('Two-step verification could not be started. Please sign in again.');
    }
  }

  async function beginFlow(kind: 'login' | 'code' | 'recovery', notice?: string) {
    setStarting(true);
    setError(null);
    try {
      if (kind === 'recovery') {
        const result = await startRecoveryFlow();
        if (result.kind === 'flow') {
          setRecoveryFlow(result.flow);
          setView('recovery');
          setError(notice ?? null);
        } else if (result.kind === 'authenticated') {
          completeSignIn(result.session);
        } else {
          await startSecondFactor(notice);
        }
        return;
      }
      const result = await startLoginFlow(kind === 'code' ? 'aal2' : 'aal1');
      if (result.kind === 'flow') {
        setLoginFlow(result.flow);
        setView(kind);
        setError(notice ?? null);
      } else if (result.kind === 'authenticated') {
        completeSignIn(result.session);
      } else if (result.kind === 'aal2-required') {
        if (kind === 'code') {
          const state = await refreshSession();
          if (state.status === 'authenticated') completeSignIn(state.session);
          else setError(notice ?? 'Two-step verification could not be started. Please reload the page.');
        } else {
          await startSecondFactor(notice);
        }
      } else if (kind === 'code') {
        const restarted = await startLoginFlow('aal1');
        if (restarted.kind === 'flow') {
          setLoginFlow(restarted.flow);
          setView('login');
          setError(notice ?? 'Please sign in with your password to continue.');
        } else if (restarted.kind === 'authenticated') {
          completeSignIn(restarted.session);
        } else {
          setError(notice ?? 'Sign-in could not be started. Please try again.');
        }
      } else {
        setError(notice ?? 'Sign-in could not be started. Please try again.');
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not start sign-in. Please try again.');
    } finally {
      setStarting(false);
    }
  }

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void beginFlow(view === 'code' ? 'code' : 'login');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function handleLoginResult(result: LoginSubmitResult, kind: 'login' | 'code') {
    switch (result.kind) {
      case 'authenticated':
        completeSignIn(result.session);
        return;
      case 'aal2':
        if (kind === 'login') await startSecondFactor();
        else await startSecondFactor('That verification could not be completed. Please try again.');
        return;
      case 'flow':
        setLoginFlow(result.flow);
        setError(result.messages.join(' '));
        return;
      case 'expired':
        await beginFlow(kind, result.message);
        return;
      case 'error':
        setError(result.message);
        return;
    }
  }

  async function handleRecoveryResult(result: RecoverySubmitResult) {
    switch (result.kind) {
      case 'flow':
        setRecoveryFlow(result.flow);
        setError(result.messages.length ? result.messages.join(' ') : null);
        if (result.flow.state === 'sent_email') setView('sent');
        return;
      case 'completed':
        if (result.settingsFlowId) pendingSettingsFlow.current = result.settingsFlowId;
        if (result.session) {
          completeSignIn(result.session);
          return;
        }
        {
          const state = await refreshSession();
          if (state.status === 'authenticated') {
            completeSignIn(state.session);
          } else if (state.status === 'aal2') {
            setRecoveryFlow(null);
            await startSecondFactor();
          } else {
            pendingSettingsFlow.current = null;
            setError('Recovery completed, but no session was found. Please sign in.');
            setView('login');
            await beginFlow('login');
          }
        }
        return;
      case 'expired':
        setRecoveryFlow(null);
        await beginFlow('recovery', result.message);
        return;
      case 'error':
        setError(result.message);
        return;
    }
  }

  async function submitLogin(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (!loginFlow) {
      setError('Sign-in is still loading. Please try again.');
      return;
    }
    const data = new FormData(event.currentTarget);
    const identifier = String(data.get('identifier') ?? '').trim();
    const password = String(data.get('password') ?? '');
    if (!identifier || !password) {
      setError('Enter your email address and password.');
      return;
    }
    setPendingAction('login');
    setError(null);
    try {
      const result = await submitPassword(loginFlow, identifier, password);
      await handleLoginResult(result, 'login');
    } catch {
      setError('Sign-in failed. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function submitCode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (!loginFlow) {
      setError('Verification is still loading. Please try again.');
      return;
    }
    const code = String(new FormData(event.currentTarget).get('totp_code') ?? '').trim();
    if (!code) {
      setError('Enter your authentication code.');
      return;
    }
    setPendingAction('code');
    setError(null);
    try {
      const result = await submitTotp(loginFlow, code);
      await handleLoginResult(result, 'code');
    } catch {
      setError('Verification failed. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function submitRecoveryEmail(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (!recoveryFlow) {
      setError('Password recovery is still loading. Please try again.');
      return;
    }
    const address = email.trim();
    if (!address) {
      setError('Enter your email address.');
      return;
    }
    setPendingAction('recovery');
    setError(null);
    try {
      const result = await requestRecoveryCode(recoveryFlow, address);
      await handleRecoveryResult(result);
    } catch {
      setError('Could not send a recovery code. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function resendRecovery() {
    if (busy) return;
    if (!recoveryFlow) {
      setError('Password recovery is still loading. Please try again.');
      return;
    }
    const address = email.trim();
    if (!address) {
      setError('Enter your email address to resend the code.');
      return;
    }
    setPendingAction('resend');
    setError(null);
    try {
      const result = await requestRecoveryCode(recoveryFlow, address);
      await handleRecoveryResult(result);
      if (result.kind === 'flow' && result.messages.length === 0) {
        toast.success('A new recovery code was sent.');
      }
    } catch {
      setError('Could not send a recovery code. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function submitRecoveryCodeForm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (!recoveryFlow) {
      setError('Password recovery is still loading. Please try again.');
      return;
    }
    const code = String(new FormData(event.currentTarget).get('code') ?? '').trim();
    if (!code) {
      setError('Enter the recovery code from your email.');
      return;
    }
    setPendingAction('verify');
    setError(null);
    try {
      const result = await submitRecoveryCode(recoveryFlow, code);
      await handleRecoveryResult(result);
    } catch {
      setError('Could not verify the recovery code. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function openRecovery() {
    if (busy) return;
    setShowPassword(false);
    setRecoveryFlow(null);
    setView('recovery');
    await beginFlow('recovery');
  }

  async function backToLogin() {
    if (busy) return;
    setError(null);
    pendingSettingsFlow.current = null;
    if (view === 'code') {
      const signedOut = await signOut();
      if (!signedOut) return;
    }
    setLoginFlow(null);
    setRecoveryFlow(null);
    setView('login');
    await beginFlow('login');
  }

  return (
    <main className="grid min-h-dvh md:grid-cols-2">
      <section className="flex min-h-dvh flex-col px-7 py-8 sm:px-12 lg:px-[5vw] lg:py-12">
        <Logo />
        <div className="my-auto w-full self-center py-12">
          <motion.div
            key={view}
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.34 }}
            className="mx-auto w-full max-w-[380px]"
          >
            {view === 'sent' && <MailCheck size={34} className="mb-4 text-primary" />}
            <h1 className="text-[34px] lg:text-[38px]">{title}</h1>
            <p className="mt-2 text-[15px] text-muted-foreground">{subtitle}</p>
            {error && (
              <p
                role="alert"
                className="mt-4 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] leading-5 text-destructive"
              >
                {error}
              </p>
            )}
            <form
              className="mt-9 grid gap-6"
              onSubmit={
                view === 'login'
                  ? submitLogin
                  : view === 'code'
                    ? submitCode
                    : view === 'recovery'
                      ? submitRecoveryEmail
                      : submitRecoveryCodeForm
              }
            >
              {view === 'code' ? (
                <div className="field">
                  <Label htmlFor="code">Authentication code</Label>
                  <Input
                    id="code"
                    name="totp_code"
                    required
                    inputMode="numeric"
                    maxLength={6}
                    pattern="[0-9]{6}"
                    className="h-12! text-center text-lg! tracking-[.4em]"
                    placeholder="000000"
                    autoComplete="one-time-code"
                    disabled={busy}
                  />
                </div>
              ) : view === 'sent' ? (
                <div className="field">
                  <Label htmlFor="code">Recovery code</Label>
                  <Input
                    id="code"
                    name="code"
                    required
                    inputMode="numeric"
                    maxLength={6}
                    pattern="[0-9]{6}"
                    className="h-12! text-center text-lg! tracking-[.4em]"
                    placeholder="000000"
                    autoComplete="one-time-code"
                    disabled={busy}
                  />
                </div>
              ) : (
                <div className="field gap-2.5">
                  <Label htmlFor="identifier">Email address</Label>
                  <Input
                    id="identifier"
                    type="email"
                    name={login ? 'identifier' : 'email'}
                    autoComplete="email"
                    className="h-[46px]! px-3.5"
                    required
                    disabled={busy}
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    placeholder="you@example.com"
                  />
                </div>
              )}
              {login && (
                <div className="field gap-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <Label htmlFor="password">Password</Label>
                    <button
                      type="button"
                      className="text-[13px] font-medium text-brand-text hover:underline"
                      disabled={busy}
                      onClick={() => void openRecovery()}
                    >
                      Forgot password?
                    </button>
                  </div>
                  <div className="relative">
                    <Input
                      id="password"
                      name="password"
                      type={showPassword ? 'text' : 'password'}
                      required
                      autoComplete="current-password"
                      disabled={busy}
                      className="h-[46px]! pr-12 pl-3.5"
                      placeholder="Enter your password"
                    />
                    <button
                      className="icon-btn absolute top-1/2 right-2 -translate-y-1/2"
                      type="button"
                      disabled={busy}
                      aria-label={showPassword ? 'Hide password' : 'Show password'}
                      onClick={() => setShowPassword(!showPassword)}
                    >
                      {showPassword ? <EyeOff size={17} /> : <Eye size={17} />}
                    </button>
                  </div>
                </div>
              )}
              {view === 'sent' ? (
                <>
                  <Button
                    type="submit"
                    name="method"
                    value="code"
                    className="mt-1 h-[46px]"
                    disabled={busy || !flowReady}
                  >
                    {pendingAction === 'verify' ? 'Verifying…' : 'Verify code'}
                    <ArrowRight className="size-[17px]" />
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    className="h-[46px]"
                    disabled={busy || !flowReady}
                    onClick={() => void resendRecovery()}
                  >
                    {pendingAction === 'resend' ? 'Sending…' : 'Resend code'}
                  </Button>
                </>
              ) : (
                <Button
                  type="submit"
                  name="method"
                  value={login ? 'password' : view === 'code' ? 'totp' : 'code'}
                  className="mt-1 h-[46px]"
                  disabled={busy || !flowReady}
                >
                  {view === 'login'
                    ? pendingAction === 'login'
                      ? 'Signing in…'
                      : 'Sign in'
                    : view === 'code'
                      ? pendingAction === 'code'
                        ? 'Verifying…'
                        : 'Verify code'
                      : pendingAction === 'recovery'
                        ? 'Sending code…'
                        : 'Send recovery code'}
                  <ArrowRight className="size-[17px]" />
                </Button>
              )}
            </form>
            {login && (
              <p className="mt-7 text-[15px] text-muted-foreground">
                Don’t have an account?{' '}
                <button
                  type="button"
                  className="font-medium text-brand-text hover:underline disabled:opacity-60"
                  disabled={busy}
                  onClick={() => go('register')}
                >
                  Create account
                </button>
              </p>
            )}
            {!login && (
              <button
                type="button"
                className="text-btn mt-7"
                disabled={busy}
                onClick={() => void backToLogin()}
              >
                <ArrowLeft size={16} />
                Back to sign in
              </button>
            )}
          </motion.div>
        </div>
        <div className="flex items-center gap-2 text-[13px] text-muted-foreground">
          <LockKeyhole size={15} />
          Protected by Ory Kratos.
        </div>
      </section>
      <div className="relative hidden overflow-hidden bg-primary md:block">
        <motion.img
          src="/media/fold.jpg"
          alt=""
          className="absolute inset-0 size-full object-cover"
          initial={{ scale: 1.055 }}
          animate={{ scale: 1 }}
          transition={{ duration: 1, ease: 'easeOut' }}
        />
      </div>
    </main>
  );
}
