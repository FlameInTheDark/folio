import { useEffect, useRef, useState, type FormEvent } from 'react';
import { motion } from 'framer-motion';
import { ArrowLeft, ArrowRight, Eye, EyeOff, LockKeyhole, ShieldCheck } from 'lucide-react';
import type { RegistrationFlow } from '@ory/client-fetch';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Input } from '@/components/ui/input';
import { Logo } from '@/components/graphics';
import { startRegistrationFlow, submitRegistration, type RegistrationSubmitResult } from '@/lib/auth';
import { validateInvitationToken, type AdminInvitationValidation } from '@/lib/admin';
import { useWorkspace } from '@/lib/workspace';

export function Register() {
  const { establishSession, go, query, instance, instanceLoaded } = useWorkspace();
  const [registrationFlow, setRegistrationFlow] = useState<RegistrationFlow | null>(null);
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [starting, setStarting] = useState(false);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [inviteToken, setInviteToken] = useState(() => query.get('invite')?.trim() ?? '');
  const [inviteInput, setInviteInput] = useState(() => query.get('invite')?.trim() ?? '');
  const [inviteValidation, setInviteValidation] = useState<AdminInvitationValidation | null>(null);
  const [inviteLoading, setInviteLoading] = useState(false);
  const started = useRef(false);
  const busy = starting || creating;
  const flowReady = registrationFlow !== null;
  const inviteOnly = Boolean(instance.invite_only);
  const inviteGate = instanceLoaded && inviteOnly && !inviteValidation?.valid;
  const awaitingInstance = !instanceLoaded;
  const invitedEmail = inviteOnly && inviteValidation?.valid ? inviteValidation.email ?? '' : '';

  async function beginRegistration(notice?: string) {
    setStarting(true);
    setError(null);
    try {
      const result = await startRegistrationFlow();
      if (result.kind === 'flow') {
        setRegistrationFlow(result.flow);
        setError(notice ?? null);
      } else if (result.kind === 'authenticated') {
        establishSession(result.session);
      } else {
        go('login');
      }
    } catch (err) {
      setRegistrationFlow(null);
      setError(err instanceof Error ? err.message : 'Could not start registration. Please try again.');
    } finally {
      setStarting(false);
    }
  }

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void beginRegistration();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!instanceLoaded || !inviteOnly || !inviteToken) {
      setInviteValidation(null);
      setInviteLoading(false);
      return;
    }
    let cancelled = false;
    setInviteLoading(true);
    validateInvitationToken(inviteToken)
      .then((result) => {
        if (cancelled) return;
        setInviteValidation(result);
        if (result.valid && result.email) setEmail(result.email);
      })
      .catch(() => {
        if (!cancelled) {
          setInviteValidation({ valid: false, reason: 'Could not validate this invitation. Please try again.' });
        }
      })
      .finally(() => {
        if (!cancelled) setInviteLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [instanceLoaded, inviteOnly, inviteToken]);

  async function handleResult(result: RegistrationSubmitResult) {
    switch (result.kind) {
      case 'authenticated':
        establishSession(result.session);
        return;
      case 'created':
        go('verification', '', { email: (invitedEmail || email).trim() });
        return;
      case 'flow':
        setRegistrationFlow(result.flow);
        setError(result.messages.join(' '));
        return;
      case 'expired':
        setRegistrationFlow(null);
        await beginRegistration(result.message);
        return;
      case 'error':
        setError(result.message);
        return;
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (inviteGate) return;
    if (!registrationFlow) {
      setError('Registration is still loading. Please try again.');
      return;
    }
    const data = new FormData(event.currentTarget);
    const fullName = name.trim();
    const address = (invitedEmail || email).trim();
    const password = String(data.get('password') ?? '');
    const confirm = String(data.get('confirm') ?? '');
    if (!fullName) {
      setError('Enter your name.');
      return;
    }
    if (!address) {
      setError('Enter your email address.');
      return;
    }
    if (!password) {
      setError('Enter a password.');
      return;
    }
    if (password !== confirm) {
      setError('Passwords do not match.');
      return;
    }
    setCreating(true);
    setError(null);
    try {
      const result = await submitRegistration(registrationFlow, {
        name: fullName,
        email: address,
        password,
        inviteCode: inviteOnly ? inviteToken : undefined,
      });
      await handleResult(result);
    } catch {
      setError('Could not create your account. Please try again.');
    } finally {
      setCreating(false);
    }
  }

  function submitInvite(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const next = inviteInput.trim();
    if (!next) {
      setError('Enter your invitation code.');
      return;
    }
    setError(null);
    setInviteValidation(null);
    setInviteToken(next);
  }

  const title = 'Create account';
  const subtitle = inviteOnly
    ? inviteValidation?.valid
      ? `You've been invited to ${instance.workspace_name || 'this workspace'}. Create your account to join.`
      : `Registration for ${instance.workspace_name || 'this workspace'} is invite-only. Enter an invitation code to continue.`
    : 'Start using Folio with your own workspace. The first account becomes the system administrator.';

  return (
    <main className="grid min-h-dvh md:grid-cols-2">
      <section className="flex min-h-dvh flex-col px-7 py-8 sm:px-12 lg:px-[5vw] lg:py-12">
        <Logo />
        <div className="my-auto w-full self-center py-12">
          <motion.div
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.34 }}
            className="mx-auto w-full max-w-[380px]"
          >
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
            {awaitingInstance ? (
              <div className="mt-9 text-[14px] text-muted-foreground">Loading registration options...</div>
            ) : inviteGate ? (
              <form className="mt-9 grid gap-6" onSubmit={submitInvite}>
                <div className="field gap-2.5">
                  <Label htmlFor="invite-code">Invitation code</Label>
                  <Input
                    id="invite-code"
                    value={inviteInput}
                    onChange={(event) => setInviteInput(event.target.value)}
                    autoComplete="off"
                    className="h-[46px]! px-3.5"
                    placeholder="Paste your invitation code"
                    required
                    disabled={inviteLoading}
                  />
                  {inviteValidation && !inviteValidation.valid && (
                    <p className="text-[13px] text-destructive" role="alert">
                      {inviteValidation.reason || 'This invitation is not valid.'}
                    </p>
                  )}
                </div>
                <Button type="submit" className="mt-1 h-[46px]" disabled={inviteLoading || !inviteInput.trim()}>
                  {inviteLoading ? 'Checking invitation...' : 'Continue'}
                  <ArrowRight className="size-[17px]" />
                </Button>
              </form>
            ) : (
              <form className="mt-9 grid gap-6" onSubmit={submit}>
                {inviteOnly && invitedEmail && (
                  <div className="flex items-start gap-2.5 rounded-md border border-primary/20 bg-brand-light px-3 py-2.5 text-[13px] leading-5">
                    <ShieldCheck size={17} className="mt-0.5 shrink-0 text-brand-text" />
                    <span>
                      Invitation verified for <strong className="font-[600]">{invitedEmail}</strong>.
                    </span>
                  </div>
                )}
                <div className="field gap-2.5">
                  <Label htmlFor="name">Full name</Label>
                  <Input
                    id="name"
                    name="traits.name"
                    autoComplete="name"
                    className="h-[46px]! px-3.5"
                    required
                    disabled={busy}
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    maxLength={64}
                    placeholder="Your name"
                  />
                </div>
                <div className="field gap-2.5">
                  <Label htmlFor="email">Email address</Label>
                  <Input
                    id="email"
                    name="traits.email"
                    type="email"
                    autoComplete="email"
                    className="h-[46px]! px-3.5"
                    required
                    disabled={busy || Boolean(invitedEmail)}
                    value={invitedEmail || email}
                    onChange={(e) => setEmail(e.target.value)}
                    placeholder="you@example.com"
                  />
                </div>
                <div className="field gap-2.5">
                  <Label htmlFor="password">Password</Label>
                  <div className="relative">
                    <Input
                      id="password"
                      name="password"
                      type={showPassword ? 'text' : 'password'}
                      required
                      minLength={8}
                      autoComplete="new-password"
                      disabled={busy}
                      className="h-[46px]! pr-12 pl-3.5"
                      placeholder="Create a password"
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
                <div className="field gap-2.5">
                  <Label htmlFor="confirm">Confirm password</Label>
                  <Input
                    id="confirm"
                    name="confirm"
                    type="password"
                    required
                    minLength={8}
                    autoComplete="new-password"
                    disabled={busy}
                    className="h-[46px]! px-3.5"
                    placeholder="Repeat your password"
                  />
                </div>
                <Button
                  type="submit"
                  name="method"
                  value="password"
                  className="mt-1 h-[46px]"
                  disabled={busy || !flowReady || inviteLoading}
                >
                  {creating ? 'Creating account...' : 'Create account'}
                  <ArrowRight className="size-[17px]" />
                </Button>
              </form>
            )}
            <button type="button" className="text-btn mt-7" disabled={busy} onClick={() => go('login')}>
              <ArrowLeft size={16} />
              Back to sign in
            </button>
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
