import {
  Configuration,
  FrontendApi,
  type ContinueWith,
  type LoginFlow,
  type RecoveryFlow,
  type RegistrationFlow,
  type Session,
  type SettingsFlow,
  type UiNode,
  type UiNodeInputAttributes,
  type UiText,
  type VerificationFlow,
} from '@ory/client-fetch';

const configuration = new Configuration({
  basePath: window.location.origin,
  credentials: 'include',
  headers: { Accept: 'application/json' },
});

export const ory = new FrontendApi(configuration);

type JsonObject = Record<string, unknown>;

function isObject(value: unknown): value is JsonObject {
  return typeof value === 'object' && value !== null;
}

interface ErrorBody {
  status?: number;
  error?: { id?: string; reason?: string; message?: string; details?: JsonObject };
  redirect_browser_to?: string;
  use_flow_id?: string;
  continue_with?: ContinueWith[];
  ui?: { messages?: UiText[]; nodes?: UiNode[] };
  id?: string;
  state?: unknown;
  [key: string]: unknown;
}

async function readError(err: unknown): Promise<ErrorBody> {
  const response = isObject(err) ? (err.response as Response | undefined) : undefined;
  if (!response || typeof response.clone !== 'function') return {};
  let body: unknown = null;
  try {
    body = await response.clone().json();
  } catch {
    /* The error response may be empty or not JSON. */
  }
  return { ...(isObject(body) ? body : {}), status: response.status };
}

function uiErrorMessages(ui: { messages?: UiText[]; nodes?: UiNode[] } | undefined): string[] {
  if (!ui) return [];
  const found: string[] = [];
  const push = (text: string | undefined) => {
    const value = text?.trim();
    if (value && !found.includes(value)) found.push(value);
  };
  for (const message of ui.messages ?? []) {
    if (message.type === 'error') push(message.text);
  }
  for (const node of ui.nodes ?? []) {
    for (const message of node.messages ?? []) {
      if (message.type === 'error') push(message.text);
    }
  }
  return found;
}

function redirectTarget(body: ErrorBody): string | undefined {
  const details = body.error?.details;
  const detailRedirect =
    details && typeof details.redirect_browser_to === 'string' ? details.redirect_browser_to : undefined;
  return body.redirect_browser_to ?? detailRedirect;
}

function messageForError(body: ErrorBody, fallback: string): string {
  const id = body.error?.id;
  switch (id) {
    case 'security_csrf_violation':
      return 'Your session expired. Please try again.';
    case 'self_service_flow_expired':
      return 'This request expired. Please try again.';
    case 'self_service_flow_replaced':
      return 'This form was replaced by a newer one. Please try again.';
    case 'session_refresh_required':
      return 'Please sign in again to continue.';
    case 'session_inactive':
      return 'Your session expired. Please sign in again.';
    case 'session_aal2_required':
      return 'Two-step verification is required to continue.';
    case 'session_aal1_required':
      return 'Please sign in with your password first.';
    case 'self_service_flow_disabled':
      return 'This sign-in method is not available.';
    case 'security_rate_limit_exceeded':
    case 'rate_limit_exceeded':
      return 'Too many attempts. Wait a moment and try again.';
    default:
      break;
  }
  if (body.status === 429) return 'Too many attempts. Wait a moment and try again.';
  const uiErrors = uiErrorMessages(body.ui);
  if (uiErrors.length) return uiErrors[0];
  const error = body.error;
  if (error?.message) return error.message;
  if (error?.reason) return error.reason;
  if (error?.id) return error.id;
  return fallback;
}

function asFlow<T extends { id: string; ui: { nodes: UiNode[]; messages?: UiText[] } }>(body: ErrorBody): T | null {
  if (typeof body.id === 'string' && isObject(body.ui) && Array.isArray(body.ui.nodes)) {
    return body as unknown as T;
  }
  return null;
}

function inputAttributes(node: UiNode): UiNodeInputAttributes | null {
  if (node.type !== 'input') return null;
  return node.attributes as UiNodeInputAttributes;
}

export function csrfToken(flow: { ui: { nodes: UiNode[] } }, group?: string): string | undefined {
  let fallback: string | undefined;
  for (const node of flow.ui.nodes) {
    const attributes = inputAttributes(node);
    if (attributes?.name !== 'csrf_token' || typeof attributes.value !== 'string') continue;
    if (!group || node.group === group) return attributes.value;
    fallback ??= attributes.value;
  }
  return fallback;
}

export type SessionState =
  | { status: 'authenticated'; session: Session }
  | { status: 'aal2' }
  | { status: 'anonymous' };

export async function getSession(): Promise<SessionState> {
  try {
    const session = await ory.toSession();
    return { status: 'authenticated', session };
  } catch (err) {
    const body = await readError(err);
    const id = body.error?.id;
    if (id === 'session_inactive' || body.status === 401) return { status: 'anonymous' };
    if (id === 'session_aal2_required') return { status: 'aal2' };
    throw new Error(messageForError(body, 'Could not check your sign-in session.'));
  }
}

export type LoginStartResult =
  | { kind: 'flow'; flow: LoginFlow }
  | { kind: 'authenticated'; session: Session }
  | { kind: 'aal2-required' }
  | { kind: 'password-required' };

export async function startLoginFlow(aal: 'aal1' | 'aal2' = 'aal1'): Promise<LoginStartResult> {
  try {
    const flow = await ory.createBrowserLoginFlow(aal === 'aal2' ? { aal: 'aal2' } : undefined);
    return { kind: 'flow', flow };
  } catch (err) {
    const body = await readError(err);
    const id = body.error?.id;
    if (id === 'session_already_available') {
      const state = await getSession();
      if (state.status === 'authenticated') return { kind: 'authenticated', session: state.session };
      if (state.status === 'aal2') return { kind: 'aal2-required' };
      return { kind: 'password-required' };
    }
    if (id === 'session_aal1_required') return { kind: 'password-required' };
    if (id === 'session_aal2_required') return { kind: 'aal2-required' };
    throw new Error(messageForError(body, 'Could not start sign-in.'));
  }
}

export type LoginSubmitResult =
  | { kind: 'authenticated'; session: Session }
  | { kind: 'aal2' }
  | { kind: 'flow'; flow: LoginFlow; messages: string[] }
  | { kind: 'expired'; message: string }
  | { kind: 'error'; message: string };

async function handleLoginFailure(err: unknown): Promise<LoginSubmitResult> {
  const body = await readError(err);
  const id = body.error?.id;
  const flow = asFlow<LoginFlow>(body);
  if (flow) {
    const messages = uiErrorMessages(flow.ui);
    return {
      kind: 'flow',
      flow,
      messages: messages.length ? messages : [messageForError(body, 'Sign-in failed. Check your details and try again.')],
    };
  }
  if (id === 'browser_location_change_required') {
    const target = redirectTarget(body);
    if (!target || /[?&]aal=aal2\b/.test(target) || body.status === 422) return { kind: 'aal2' };
    return { kind: 'error', message: messageForError(body, 'Additional verification is required.') };
  }
  if (id === 'session_aal2_required') return { kind: 'aal2' };
  if (id === 'session_already_available') {
    const state = await getSession();
    if (state.status === 'authenticated') return { kind: 'authenticated', session: state.session };
    if (state.status === 'aal2') return { kind: 'aal2' };
    return { kind: 'error', message: 'Sign-in could not be completed. Please try again.' };
  }
  if (
    id === 'self_service_flow_expired' ||
    id === 'self_service_flow_replaced' ||
    body.status === 410 ||
    typeof body.use_flow_id === 'string'
  ) {
    return {
      kind: 'expired',
      message:
        id === 'self_service_flow_replaced'
          ? 'This sign-in was started in another window. Please try again.'
          : 'Your sign-in session expired. Please try again.',
    };
  }
  return { kind: 'error', message: messageForError(body, 'Sign-in failed. Please try again.') };
}

export async function submitPassword(flow: LoginFlow, identifier: string, password: string): Promise<LoginSubmitResult> {
  try {
    const result = await ory.updateLoginFlow({
      flow: flow.id,
      updateLoginFlowBody: {
        method: 'password',
        identifier,
        password,
        csrf_token: csrfToken(flow),
      },
    });
    return { kind: 'authenticated', session: result.session };
  } catch (err) {
    return handleLoginFailure(err);
  }
}

export async function submitTotp(flow: LoginFlow, totpCode: string): Promise<LoginSubmitResult> {
  try {
    const result = await ory.updateLoginFlow({
      flow: flow.id,
      updateLoginFlowBody: {
        method: 'totp',
        totp_code: totpCode,
        csrf_token: csrfToken(flow),
      },
    });
    return { kind: 'authenticated', session: result.session };
  } catch (err) {
    return handleLoginFailure(err);
  }
}

export type RegistrationStartResult =
  | { kind: 'flow'; flow: RegistrationFlow }
  | { kind: 'authenticated'; session: Session }
  | { kind: 'aal2-required' };

export async function startRegistrationFlow(): Promise<RegistrationStartResult> {
  try {
    const flow = await ory.createBrowserRegistrationFlow();
    return { kind: 'flow', flow };
  } catch (err) {
    const body = await readError(err);
    const id = body.error?.id;
    if (id === 'session_already_available' || body.status === 400) {
      const state = await getSession().catch((): SessionState => ({ status: 'anonymous' }));
      if (state.status === 'authenticated') return { kind: 'authenticated', session: state.session };
      if (state.status === 'aal2') return { kind: 'aal2-required' };
    }
    throw new Error(messageForError(body, 'Could not start registration.'));
  }
}

export type RegistrationSubmitResult =
  | { kind: 'authenticated'; session: Session }
  | { kind: 'created'; identityId?: string }
  | { kind: 'flow'; flow: RegistrationFlow; messages: string[] }
  | { kind: 'expired'; message: string }
  | { kind: 'error'; message: string };

async function handleRegistrationFailure(err: unknown): Promise<RegistrationSubmitResult> {
  const body = await readError(err);
  const id = body.error?.id;
  const flow = asFlow<RegistrationFlow>(body);
  if (flow) {
    const messages = uiErrorMessages(flow.ui);
    return {
      kind: 'flow',
      flow,
      messages: messages.length
        ? messages
        : [messageForError(body, 'Could not create your account. Check your details and try again.')],
    };
  }
  if (id === 'browser_location_change_required') {
    const state = await getSession().catch((): SessionState => ({ status: 'anonymous' }));
    if (state.status === 'authenticated') return { kind: 'authenticated', session: state.session };
    return { kind: 'created' };
  }
  if (id === 'session_already_available') {
    const state = await getSession().catch((): SessionState => ({ status: 'anonymous' }));
    if (state.status === 'authenticated') return { kind: 'authenticated', session: state.session };
    if (state.status === 'aal2') {
      return { kind: 'error', message: 'Finish signing in before creating another account.' };
    }
    return { kind: 'error', message: 'Sign-in could not be completed. Please try again.' };
  }
  if (
    id === 'security_csrf_violation' ||
    id === 'self_service_flow_expired' ||
    id === 'self_service_flow_replaced' ||
    body.status === 410 ||
    typeof body.use_flow_id === 'string'
  ) {
    return {
      kind: 'expired',
      message:
        id === 'self_service_flow_replaced'
          ? 'This registration was started in another window. Please try again.'
          : 'Your registration session expired. Please try again.',
    };
  }
  return { kind: 'error', message: messageForError(body, 'Could not create your account. Please try again.') };
}

export async function submitRegistration(
  flow: RegistrationFlow,
  details: { name: string; email: string; password: string; inviteCode?: string },
): Promise<RegistrationSubmitResult> {
  const name = details.name.trim();
  const inviteCode = details.inviteCode?.trim();
  try {
    const result = await ory.updateRegistrationFlow({
      flow: flow.id,
      updateRegistrationFlowBody: {
        method: 'password',
        password: details.password,
        traits: {
          email: details.email.trim(),
          ...(name ? { name } : {}),
          ...(inviteCode ? { invite_code: inviteCode } : {}),
        },
        csrf_token: csrfToken(flow),
      },
    });
    if (result.session) return { kind: 'authenticated', session: result.session };
    return { kind: 'created', identityId: result.identity?.id };
  } catch (err) {
    return handleRegistrationFailure(err);
  }
}

export type RecoveryStartResult =
  | { kind: 'flow'; flow: RecoveryFlow }
  | { kind: 'authenticated'; session: Session }
  | { kind: 'aal2-required' };

export async function startRecoveryFlow(): Promise<RecoveryStartResult> {
  try {
    const flow = await ory.createBrowserRecoveryFlow();
    return { kind: 'flow', flow };
  } catch (err) {
    const body = await readError(err);
    const id = body.error?.id;
    if (id === 'session_already_available' || body.status === 400) {
      const state = await getSession().catch((): SessionState => ({ status: 'anonymous' }));
      if (state.status === 'authenticated') return { kind: 'authenticated', session: state.session };
      if (state.status === 'aal2') return { kind: 'aal2-required' };
    }
    throw new Error(messageForError(body, 'Could not start password recovery.'));
  }
}

export type RecoverySubmitResult =
  | { kind: 'flow'; flow: RecoveryFlow; messages: string[] }
  | { kind: 'completed'; session: Session | null; settingsFlowId?: string }
  | { kind: 'expired'; message: string }
  | { kind: 'error'; message: string };

function settingsFlowFromContinueWith(continueWith: ContinueWith[] | undefined): string | undefined {
  for (const item of continueWith ?? []) {
    if (item.action === 'show_settings_ui') return item.flow?.id;
    if (item.action === 'redirect_browser_to') {
      const flow = settingsFlowFromUrl(item.redirect_browser_to);
      if (flow) return flow;
    }
  }
  return undefined;
}

function settingsFlowFromUrl(target: string | undefined): string | undefined {
  if (!target) return undefined;
  try {
    const url = new URL(target, window.location.origin);
    const flow = url.searchParams.get('flow');
    return flow && url.pathname.includes('settings') ? flow : undefined;
  } catch {
    return undefined;
  }
}

async function recoveryCompleted(source: {
  redirect_browser_to?: string;
  continue_with?: ContinueWith[];
}): Promise<RecoverySubmitResult> {
  const settingsFlowId =
    settingsFlowFromContinueWith(source.continue_with) ?? settingsFlowFromUrl(source.redirect_browser_to);
  let session: Session | null = null;
  try {
    const state = await getSession();
    if (state.status === 'authenticated') session = state.session;
  } catch {
    /* The caller can refresh the session after navigation. */
  }
  return { kind: 'completed', session, settingsFlowId };
}

async function handleRecoveryFailure(err: unknown, fallback: string): Promise<RecoverySubmitResult> {
  const body = await readError(err);
  const id = body.error?.id;
  const flow = asFlow<RecoveryFlow>(body);
  if (flow) {
    const messages = uiErrorMessages(flow.ui);
    return { kind: 'flow', flow, messages: messages.length ? messages : [messageForError(body, fallback)] };
  }
  const recoveryRestart = Array.isArray(body.continue_with)
    ? body.continue_with.find((item) => item.action === 'show_recovery_ui')
    : undefined;
  if (recoveryRestart) {
    return {
      kind: 'expired',
      message: 'Your recovery session expired. Request a new code and try again.',
    };
  }
  if (id === 'browser_location_change_required') {
    return recoveryCompleted({ redirect_browser_to: redirectTarget(body), continue_with: body.continue_with });
  }
  if (
    id === 'self_service_flow_expired' ||
    id === 'self_service_flow_replaced' ||
    body.status === 410 ||
    Array.isArray(body.continue_with)
  ) {
    return {
      kind: 'expired',
      message: messageForError(body, 'Your recovery session expired. Please try again.'),
    };
  }
  return { kind: 'error', message: messageForError(body, fallback) };
}

export async function requestRecoveryCode(flow: RecoveryFlow, email: string): Promise<RecoverySubmitResult> {
  try {
    const updated = await ory.updateRecoveryFlow({
      flow: flow.id,
      updateRecoveryFlowBody: {
        method: 'code',
        email,
        csrf_token: csrfToken(flow),
      },
    });
    return { kind: 'flow', flow: updated, messages: uiErrorMessages(updated.ui) };
  } catch (err) {
    return handleRecoveryFailure(err, 'Could not send a recovery code.');
  }
}

export async function submitRecoveryCode(flow: RecoveryFlow, code: string): Promise<RecoverySubmitResult> {
  try {
    const updated = await ory.updateRecoveryFlow({
      flow: flow.id,
      updateRecoveryFlowBody: {
        method: 'code',
        code,
        csrf_token: csrfToken(flow),
      },
    });
    const messages = uiErrorMessages(updated.ui);
    const settingsFlowId = settingsFlowFromContinueWith(updated.continue_with);
    const passed =
      updated.state === 'passed_challenge' || settingsFlowId !== undefined || (updated.continue_with?.length ?? 0) > 0;
    if (passed && messages.length === 0) {
      const completed = await recoveryCompleted(updated);
      if (completed.kind === 'completed' && settingsFlowId) completed.settingsFlowId = settingsFlowId;
      return completed;
    }
    return {
      kind: 'flow',
      flow: updated,
      messages: messages.length ? messages : ['That recovery code is invalid or expired.'],
    };
  } catch (err) {
    return handleRecoveryFailure(err, 'Could not verify the recovery code.');
  }
}

export type VerificationStartResult =
  | { kind: 'flow'; flow: VerificationFlow }
  | { kind: 'error'; message: string };

export type VerificationLoadResult =
  | { kind: 'flow'; flow: VerificationFlow }
  | { kind: 'expired' }
  | { kind: 'error'; message: string };

export type VerificationSubmitResult =
  | { kind: 'flow'; flow: VerificationFlow; messages: string[] }
  | { kind: 'verified'; flow: VerificationFlow }
  | { kind: 'expired'; message: string }
  | { kind: 'error'; message: string };

function isExpiredFlow(body: ErrorBody): boolean {
  const id = body.error?.id;
  return (
    id === 'security_csrf_violation' ||
    id === 'self_service_flow_expired' ||
    id === 'self_service_flow_replaced' ||
    body.status === 404 ||
    body.status === 410 ||
    typeof body.use_flow_id === 'string'
  );
}

async function handleVerificationFailure(err: unknown, fallback: string): Promise<VerificationSubmitResult> {
  const body = await readError(err);
  const flow = asFlow<VerificationFlow>(body);
  if (flow) {
    const messages = uiErrorMessages(flow.ui);
    return { kind: 'flow', flow, messages: messages.length ? messages : [messageForError(body, fallback)] };
  }
  if (isExpiredFlow(body)) {
    return {
      kind: 'expired',
      message: messageForError(body, 'Your verification session expired. Request a new code and try again.'),
    };
  }
  return { kind: 'error', message: messageForError(body, fallback) };
}

export async function startVerificationFlow(): Promise<VerificationStartResult> {
  try {
    return { kind: 'flow', flow: await ory.createBrowserVerificationFlow() };
  } catch (err) {
    const body = await readError(err);
    return {
      kind: 'error',
      message: messageForError(body, 'Could not start email verification. Please try again.'),
    };
  }
}

export async function loadVerificationFlow(flowId: string): Promise<VerificationLoadResult> {
  try {
    return { kind: 'flow', flow: await ory.getVerificationFlow({ id: flowId }) };
  } catch (err) {
    const body = await readError(err);
    if (isExpiredFlow(body)) return { kind: 'expired' };
    return { kind: 'error', message: messageForError(body, 'Could not load email verification. Please try again.') };
  }
}

export async function requestVerificationCode(
  flow: VerificationFlow,
  email: string,
): Promise<VerificationSubmitResult> {
  try {
    const updated = await ory.updateVerificationFlow({
      flow: flow.id,
      updateVerificationFlowBody: {
        method: 'code',
        email: email.trim(),
        csrf_token: csrfToken(flow),
      },
    });
    if (updated.state === 'passed_challenge') return { kind: 'verified', flow: updated };
    return { kind: 'flow', flow: updated, messages: uiErrorMessages(updated.ui) };
  } catch (err) {
    return handleVerificationFailure(err, 'Could not send a verification code.');
  }
}

export async function submitVerificationCode(
  flow: VerificationFlow,
  code: string,
): Promise<VerificationSubmitResult> {
  try {
    const updated = await ory.updateVerificationFlow({
      flow: flow.id,
      updateVerificationFlowBody: {
        method: 'code',
        code: code.trim(),
        csrf_token: csrfToken(flow),
      },
    });
    if (updated.state === 'passed_challenge') return { kind: 'verified', flow: updated };
    const messages = uiErrorMessages(updated.ui);
    return {
      kind: 'flow',
      flow: updated,
      messages: messages.length ? messages : ['That verification code is invalid or expired.'],
    };
  } catch (err) {
    return handleVerificationFailure(err, 'Could not verify the code.');
  }
}

export type SettingsFlowResult =
  | { kind: 'flow'; flow: SettingsFlow }
  | { kind: 'refresh'; message: string }
  | { kind: 'aal2'; message: string }
  | { kind: 'error'; message: string };

export async function loadSettingsFlow(flowId?: string): Promise<SettingsFlowResult> {
  try {
    let flow: SettingsFlow;
    if (flowId) {
      try {
        flow = await ory.getSettingsFlow({ id: flowId });
      } catch (err) {
        const body = await readError(err);
        const id = body.error?.id;
        const expired =
          id === 'self_service_flow_expired' ||
          id === 'self_service_flow_replaced' ||
          body.status === 404 ||
          body.status === 410;
        if (!expired) throw err;
        flow = await ory.createBrowserSettingsFlow();
      }
    } else {
      flow = await ory.createBrowserSettingsFlow();
    }
    return { kind: 'flow', flow };
  } catch (err) {
    const body = await readError(err);
    const id = body.error?.id;
    if (id === 'session_refresh_required' || id === 'session_inactive' || body.status === 401) {
      return { kind: 'refresh', message: 'Please sign in again to update your security settings.' };
    }
    if (id === 'session_aal2_required') {
      return { kind: 'aal2', message: 'Two-step verification is required. Sign in again to continue.' };
    }
    return { kind: 'error', message: messageForError(body, 'Could not load your security settings. Please try again.') };
  }
}

export type SettingsPasswordResult =
  | { kind: 'success'; flow: SettingsFlow }
  | { kind: 'flow'; flow: SettingsFlow; messages: string[] }
  | { kind: 'refresh'; message: string }
  | { kind: 'expired'; message: string }
  | { kind: 'error'; message: string };

export async function submitSettingsPassword(
  flow: SettingsFlow,
  password: string,
): Promise<SettingsPasswordResult> {
  try {
    const updated = await ory.updateSettingsFlow({
      flow: flow.id,
      updateSettingsFlowBody: {
        method: 'password',
        password,
        csrf_token: csrfToken(flow, 'password'),
      },
    });
    if (updated.state === 'success') return { kind: 'success', flow: updated };
    const messages = uiErrorMessages(updated.ui);
    return {
      kind: 'flow',
      flow: updated,
      messages: messages.length ? messages : ['Could not update your password.'],
    };
  } catch (err) {
    const body = await readError(err);
    const id = body.error?.id;
    const updated = asFlow<SettingsFlow>(body);
    if (updated) {
      const messages = uiErrorMessages(updated.ui);
      return {
        kind: 'flow',
        flow: updated,
        messages: messages.length ? messages : [messageForError(body, 'Could not update your password.')],
      };
    }
    if (id === 'session_refresh_required' || id === 'session_inactive' || body.status === 401) {
      return { kind: 'refresh', message: 'Please sign in again to change your password.' };
    }
    if (id === 'session_aal2_required') {
      return { kind: 'error', message: 'Two-step verification is required. Please sign out and sign in again.' };
    }
    if (
      id === 'self_service_flow_expired' ||
      id === 'self_service_flow_replaced' ||
      body.status === 404 ||
      body.status === 410
    ) {
      return { kind: 'expired', message: 'Your password change session expired. Please try again.' };
    }
    return { kind: 'error', message: messageForError(body, 'Could not update your password. Please try again.') };
  }
}

export type SettingsTotpResult =
  | { kind: 'success'; flow: SettingsFlow }
  | { kind: 'flow'; flow: SettingsFlow; messages: string[] }
  | { kind: 'refresh'; message: string }
  | { kind: 'aal2'; message: string }
  | { kind: 'expired'; message: string }
  | { kind: 'error'; message: string };

async function handleTotpFailure(err: unknown, fallback: string): Promise<SettingsTotpResult> {
  const body = await readError(err);
  const id = body.error?.id;
  const updated = asFlow<SettingsFlow>(body);
  if (updated) {
    const messages = uiErrorMessages(updated.ui);
    return {
      kind: 'flow',
      flow: updated,
      messages: messages.length ? messages : [messageForError(body, fallback)],
    };
  }
  if (id === 'session_refresh_required' || id === 'session_inactive' || body.status === 401) {
    return { kind: 'refresh', message: 'Please sign in again to update your security settings.' };
  }
  if (id === 'session_aal2_required') {
    return { kind: 'aal2', message: 'Two-step verification is required. Sign in again to continue.' };
  }
  if (
    id === 'self_service_flow_expired' ||
    id === 'self_service_flow_replaced' ||
    body.status === 404 ||
    body.status === 410
  ) {
    return { kind: 'expired', message: 'Your security settings session expired. Please try again.' };
  }
  return { kind: 'error', message: messageForError(body, fallback) };
}

export async function submitSettingsTotp(flow: SettingsFlow, code: string): Promise<SettingsTotpResult> {
  try {
    const updated = await ory.updateSettingsFlow({
      flow: flow.id,
      updateSettingsFlowBody: {
        method: 'totp',
        totp_code: code.trim(),
        csrf_token: csrfToken(flow, 'totp'),
      },
    });
    if (updated.state === 'success') return { kind: 'success', flow: updated };
    const messages = uiErrorMessages(updated.ui);
    return {
      kind: 'flow',
      flow: updated,
      messages: messages.length ? messages : ['That verification code is invalid. Please try again.'],
    };
  } catch (err) {
    return handleTotpFailure(err, 'Could not enable two-step verification. Please try again.');
  }
}

export async function unlinkSettingsTotp(flow: SettingsFlow): Promise<SettingsTotpResult> {
  try {
    const updated = await ory.updateSettingsFlow({
      flow: flow.id,
      updateSettingsFlowBody: {
        method: 'totp',
        totp_unlink: true,
        csrf_token: csrfToken(flow, 'totp'),
      },
    });
    if (updated.state === 'success') return { kind: 'success', flow: updated };
    const messages = uiErrorMessages(updated.ui);
    return {
      kind: 'flow',
      flow: updated,
      messages: messages.length ? messages : ['Could not disable two-step verification. Please try again.'],
    };
  } catch (err) {
    return handleTotpFailure(err, 'Could not disable two-step verification. Please try again.');
  }
}

export async function logout(): Promise<void> {
  try {
    const { logout_token } = await ory.createBrowserLogoutFlow();
    await ory.updateLogoutFlow({ token: logout_token });
  } catch (err) {
    const body = await readError(err);
    if (body.error?.id === 'session_inactive' || body.status === 401 || body.status === 404) return;
    throw new Error(messageForError(body, 'Could not sign out. Please try again.'));
  }
}
