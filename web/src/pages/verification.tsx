import { useEffect, useRef, useState, type FormEvent } from 'react';
import { motion } from 'framer-motion';
import { ArrowLeft, ArrowRight, BadgeCheck, LockKeyhole, MailCheck } from 'lucide-react';
import type { VerificationFlow } from '@ory/client-fetch';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Logo } from '@/components/graphics';
import {
  loadVerificationFlow,
  requestVerificationCode,
  startVerificationFlow,
  submitVerificationCode,
  type VerificationSubmitResult,
} from '@/lib/auth';
import { useWorkspace } from '@/lib/workspace';

type Stage = 'loading' | 'choose' | 'code' | 'success' | 'error';
type PendingAction = 'send' | 'verify' | 'resend';

function flowEmail(flow: VerificationFlow): string | undefined {
  for (const node of flow.ui.nodes) {
    const attributes = node.attributes as unknown as Record<string, unknown>;
    if (attributes.name === 'email' && typeof attributes.value === 'string' && attributes.value.trim()) {
      return attributes.value.trim();
    }
  }
  return undefined;
}

function flowSuccessMessage(flow: VerificationFlow): string | undefined {
  const message = flow.ui.messages?.find(
    (item) => (item.type === 'success' || item.type === 'info') && item.text?.trim(),
  );
  return message?.text.trim() || undefined;
}

function flowCode(flow: VerificationFlow): string | undefined {
  for (const node of flow.ui.nodes) {
    const attributes = node.attributes as unknown as Record<string, unknown>;
    if (attributes.name === 'code' && typeof attributes.value === 'string' && attributes.value.trim()) {
      return attributes.value.trim();
    }
  }
  return undefined;
}

export function VerifyEmail() {
  const { query, go, authStatus, refreshSession } = useWorkspace();
  const flowParam = query.get('flow');
  const emailParam = query.get('email')?.trim() ?? '';
  const [stage, setStage] = useState<Stage>('loading');
  const [flow, setFlow] = useState<VerificationFlow | null>(null);
  const [email, setEmail] = useState(emailParam);
  const [code, setCode] = useState('');
  const [message, setMessage] = useState<string | null>(null);
  const [successMessage, setSuccessMessage] = useState('Your email address has been verified.');
  const [starting, setStarting] = useState(true);
  const [pendingAction, setPendingAction] = useState<PendingAction | null>(null);
  const started = useRef(false);
  const busy = starting || pendingAction !== null;
  const authenticated = authStatus === 'authenticated';

  function applyFlow(next: VerificationFlow) {
    setFlow(next);
    const nextEmail = flowEmail(next);
    if (nextEmail) setEmail(nextEmail);
    if (next.state === 'passed_challenge') {
      const success = flowSuccessMessage(next);
      if (success) setSuccessMessage(success);
      setStage('success');
      setMessage(null);
      return;
    }
    if (next.state === 'sent_email') {
      setStage('code');
      return;
    }
    setStage('choose');
  }

  async function handleResult(result: VerificationSubmitResult) {
    switch (result.kind) {
      case 'verified':
        applyFlow(result.flow);
        toast.success('Email address verified.');
        void refreshSession();
        return;
      case 'flow':
        applyFlow(result.flow);
        setMessage(result.messages.length ? result.messages.join(' ') : null);
        return;
      case 'expired': {
        setMessage(result.message);
        const restarted = await startVerificationFlow();
        if (restarted.kind === 'flow') applyFlow(restarted.flow);
        else {
          setStage('error');
          setMessage(restarted.message);
        }
        return;
      }
      case 'error':
        setMessage(result.message);
        return;
    }
  }

  async function initialize() {
    setStarting(true);
    setMessage(null);
    try {
      let current: VerificationFlow | null = null;
      if (flowParam) {
        const loaded = await loadVerificationFlow(flowParam);
        if (loaded.kind === 'flow') {
          applyFlow(loaded.flow);
          const prefilled = flowCode(loaded.flow);
          if (prefilled) setCode(prefilled);
          return;
        }
        if (loaded.kind === 'error') {
          setStage('error');
          setMessage(loaded.message);
          return;
        }
        setMessage('Your verification link expired. Request a new code to continue.');
      }

      const created = await startVerificationFlow();
      if (created.kind !== 'flow') {
        setStage('error');
        setMessage(created.message);
        return;
      }
      current = created.flow;
      applyFlow(current);

      if (emailParam) {
        const sent = await requestVerificationCode(current, emailParam);
        await handleResult(sent);
      }
    } catch {
      setStage('error');
      setMessage('Could not prepare email verification. Please try again.');
    } finally {
      setStarting(false);
    }
  }

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void initialize();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function sendCode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const address = email.trim();
    if (!address) {
      setMessage('Enter your email address.');
      return;
    }
    setPendingAction('send');
    setMessage(null);
    setCode('');
    try {
      let active = flow;
      if (!active) {
        const created = await startVerificationFlow();
        if (created.kind !== 'flow') {
          setStage('error');
          setMessage(created.message);
          return;
        }
        active = created.flow;
        setFlow(active);
      }
      const result = await requestVerificationCode(active, address);
      await handleResult(result);
    } catch {
      setMessage('Could not send a verification code. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function verifyCode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (!flow) {
      setMessage('Verification is still loading. Please try again.');
      return;
    }
    const value = code.trim();
    if (!/^\d{6}$/.test(value)) {
      setMessage('Enter the 6-digit code from your email.');
      return;
    }
    setPendingAction('verify');
    setMessage(null);
    try {
      const result = await submitVerificationCode(flow, value);
      await handleResult(result);
    } catch {
      setMessage('Could not verify the code. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function resendCode() {
    if (busy) return;
    if (!flow) {
      setMessage('Verification is still loading. Please try again.');
      return;
    }
    const address = email.trim() || flowEmail(flow) || '';
    if (!address) {
      setMessage('Enter your email address to resend the code.');
      return;
    }
    setPendingAction('resend');
    setMessage(null);
    try {
      const result = await requestVerificationCode(flow, address);
      await handleResult(result);
      if (result.kind === 'flow' && result.messages.length === 0) {
        setCode('');
        toast.success('A new verification code was sent.');
      }
    } catch {
      setMessage('Could not resend the verification code. Please try again.');
    } finally {
      setPendingAction(null);
    }
  }

  async function changeEmail() {
    if (busy) return;
    setStarting(true);
    setMessage(null);
    setCode('');
    try {
      const created = await startVerificationFlow();
      if (created.kind !== 'flow') {
        setStage('error');
        setMessage(created.message);
        return;
      }
      applyFlow(created.flow);
      setEmail('');
    } catch {
      setStage('error');
      setMessage('Could not start a new verification. Please try again.');
    } finally {
      setStarting(false);
    }
  }

  function leavePage() {
    if (busy) return;
    if (authenticated) go('settings', 'profile');
    else go('login');
  }

  const heading =
    stage === 'success'
      ? 'Email confirmed'
      : stage === 'error'
        ? 'Verification unavailable'
        : stage === 'code'
          ? 'Check your inbox'
          : 'Confirm your email';
  const subtitle =
    stage === 'success'
      ? successMessage
      : stage === 'error'
        ? 'We could not continue verifying your email address.'
        : stage === 'code'
          ? `Enter the 6-digit code we sent to ${email.trim() || 'your email address'}.`
          : 'Enter your email address and we’ll send you a verification code.';

  return (
    <main className="grid min-h-dvh md:grid-cols-2">
      <section className="flex min-h-dvh flex-col px-7 py-8 sm:px-12 lg:px-[5vw] lg:py-12">
        <Logo />
        <div className="my-auto w-full self-center py-12">
          <motion.div
            key={stage}
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.34 }}
            className="mx-auto w-full max-w-[380px]"
          >
            {stage === 'success' ? (
              <BadgeCheck size={34} className="mb-4 text-primary" />
            ) : stage === 'code' ? (
              <MailCheck size={34} className="mb-4 text-primary" />
            ) : null}
            <h1 className="text-[34px] lg:text-[38px]">{heading}</h1>
            <p className="mt-2 text-[15px] text-muted-foreground">{subtitle}</p>
            {message && stage !== 'success' && (
              <p
                role="alert"
                className="mt-4 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[13px] leading-5 text-destructive"
              >
                {message}
              </p>
            )}
            {stage === 'loading' ? (
              <div className="mt-9 flex items-center gap-2 text-sm text-muted-foreground" aria-busy="true">
                <span className="size-4 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-foreground" />
                Preparing verification…
              </div>
            ) : stage === 'success' ? (
              <Button type="button" className="mt-9 h-[46px] w-full" onClick={leavePage}>
                {authenticated ? 'Back to settings' : 'Sign in'}
                <ArrowRight className="size-[17px]" />
              </Button>
            ) : stage === 'error' ? (
              <Button type="button" className="mt-9 h-[46px] w-full" onClick={leavePage}>
                {authenticated ? 'Back to settings' : 'Back to sign in'}
                <ArrowRight className="size-[17px]" />
              </Button>
            ) : (
              <form className="mt-9 grid gap-6" onSubmit={stage === 'code' ? verifyCode : sendCode}>
                {stage === 'code' ? (
                  <div className="field gap-2.5">
                    <Label htmlFor="verification-code">Verification code</Label>
                    <Input
                      id="verification-code"
                      name="code"
                      required
                      inputMode="numeric"
                      maxLength={6}
                      pattern="[0-9]{6}"
                      value={code}
                      onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
                      className="h-12! text-center text-lg! tracking-[.4em]"
                      placeholder="000000"
                      autoComplete="one-time-code"
                      disabled={busy}
                    />
                  </div>
                ) : (
                  <div className="field gap-2.5">
                    <Label htmlFor="verification-email">Email address</Label>
                    <Input
                      id="verification-email"
                      name="email"
                      type="email"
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
                <Button type="submit" className="mt-1 h-[46px]" disabled={busy || flow === null}>
                  {stage === 'code'
                    ? pendingAction === 'verify'
                      ? 'Verifying…'
                      : 'Verify email'
                    : pendingAction === 'send'
                      ? 'Sending code…'
                      : 'Send verification code'}
                  <ArrowRight className="size-[17px]" />
                </Button>
                {stage === 'code' && (
                  <>
                    <Button
                      type="button"
                      variant="outline"
                      className="h-[46px]"
                      disabled={busy}
                      onClick={() => void resendCode()}
                    >
                      {pendingAction === 'resend' ? 'Sending…' : 'Resend code'}
                    </Button>
                    <button
                      type="button"
                      className="text-btn justify-center"
                      disabled={busy}
                      onClick={() => void changeEmail()}
                    >
                      Use a different email address
                    </button>
                  </>
                )}
              </form>
            )}
            {stage !== 'success' && stage !== 'error' && (
              <button
                type="button"
                className="text-btn mt-7"
                disabled={busy}
                onClick={leavePage}
              >
                <ArrowLeft size={16} />
                {authenticated ? 'Back to settings' : 'Back to sign in'}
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
