import { AdminApi } from './api/apis/admin-api';
import { InstanceApi } from './api/apis/instance-api';
import { InvitationsApi } from './api/apis/invitations-api';
import { Configuration } from './api/configuration';
import type { AdminAIStatus } from './api/models/admin-aistatus';
import type { AdminInvitation } from './api/models/admin-invitation';
import type { AdminInvitationDelivery } from './api/models/admin-invitation-delivery';
import type { AdminInvitationValidation } from './api/models/admin-invitation-validation';
import type { AdminMember } from './api/models/admin-member';
import type { AdminModel } from './api/models/admin-model';
import type { AdminProvider } from './api/models/admin-provider';
import type { AdminProviderTestResponse } from './api/models/admin-provider-test-response';
import type { AdminPublicInstance } from './api/models/admin-public-instance';
import type { AdminRequestInvitation } from './api/models/admin-request-invitation';
import type { AdminRequestProvider } from './api/models/admin-request-provider';
import type { AdminRequestSettings } from './api/models/admin-request-settings';
import type { AdminRequestUpdateMember } from './api/models/admin-request-update-member';
import type { AdminResponseAudit } from './api/models/admin-response-audit';
import type { AdminResponseSettings } from './api/models/admin-response-settings';
import type { AdminSettings } from './api/models/admin-settings';

const configuration = new Configuration({
  basePath: '/api/v1',
  baseOptions: { withCredentials: true },
});

const adminApi = new AdminApi(configuration);
const instanceApi = new InstanceApi(configuration);
const invitationsApi = new InvitationsApi(configuration);

export type {
  AdminAIStatus,
  AdminInvitation,
  AdminInvitationDelivery,
  AdminInvitationValidation,
  AdminMember,
  AdminModel,
  AdminProvider,
  AdminProviderTestResponse,
  AdminPublicInstance,
  AdminResponseAudit,
  AdminResponseSettings,
  AdminSettings,
};

export function adminApiError(error: unknown, fallback: string): string {
  if (typeof error === 'object' && error !== null && 'response' in error) {
    const response = (error as { response?: { status?: number; data?: unknown } }).response;
    const data = response?.data;
    if (typeof data === 'object' && data !== null) {
      const record = data as { error?: unknown; Error?: unknown };
      const message = record.error ?? record.Error;
      if (typeof message === 'string' && message.trim()) return message;
    }
    if (response?.status === 403) return 'System administrator access is required.';
    if (response?.status === 409) return 'This item was changed by another administrator. Reload and try again.';
  }
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

export async function getPublicInstance(): Promise<AdminPublicInstance> {
  const response = await instanceApi.getInstance();
  return response.data;
}

export async function validateInvitationToken(token: string): Promise<AdminInvitationValidation> {
  const response = await invitationsApi.validateInvitation({ token });
  return response.data;
}

export async function getAdminSettings(): Promise<AdminResponseSettings> {
  const response = await adminApi.getAdminSettings();
  return response.data;
}

export async function updateAdminSettings(settings: AdminSettings, version: number): Promise<AdminResponseSettings> {
  const payload: AdminRequestSettings = { settings, version };
  const response = await adminApi.updateAdminSettings({ adminRequestSettings: payload });
  return response.data;
}

export async function listAdminMembers(): Promise<AdminMember[]> {
  const response = await adminApi.listAdminMembers();
  return response.data.items ?? [];
}

export async function updateAdminMember(
  id: string,
  changes: Pick<AdminRequestUpdateMember, 'system_admin' | 'disabled'>,
): Promise<AdminMember> {
  const response = await adminApi.updateAdminMember({ id, adminRequestUpdateMember: changes });
  return response.data;
}

export async function revokeMemberSessions(id: string): Promise<void> {
  await adminApi.revokeAdminMemberSessions({ id });
}

export async function listAdminInvitations(limit = 200, offset = 0): Promise<AdminInvitation[]> {
  const response = await adminApi.listAdminInvitations({ limit, offset });
  return response.data.items ?? [];
}

export async function createAdminInvitation(data: AdminRequestInvitation): Promise<AdminInvitationDelivery> {
  const response = await adminApi.createAdminInvitation({ adminRequestInvitation: data });
  return response.data;
}

export async function resendAdminInvitation(id: string, expiresInDays = 7): Promise<AdminInvitationDelivery> {
  const response = await adminApi.resendAdminInvitation({
    id,
    adminRequestResendInvitation: { expires_in_days: expiresInDays },
  });
  return response.data;
}

export async function revokeAdminInvitation(id: string): Promise<void> {
  await adminApi.revokeAdminInvitation({ id });
}

export async function listAdminAudit(limit = 100, offset = 0): Promise<AdminResponseAudit> {
  const response = await adminApi.listAdminAudit({ limit, offset });
  return response.data;
}

export async function getAdminAIStatus(): Promise<AdminAIStatus> {
  const response = await adminApi.getAdminAIStatus();
  return response.data;
}

export async function reindexAllFiles(): Promise<number> {
  const response = await adminApi.adminReindex();
  return response.data.queued ?? 0;
}

export async function listAdminProviders(): Promise<AdminProvider[]> {
  const response = await adminApi.listAdminAIProviders();
  return response.data.items ?? [];
}

export async function createAdminProvider(provider: AdminRequestProvider): Promise<AdminProvider> {
  const response = await adminApi.createAdminAIProvider({ adminRequestProvider: provider });
  return response.data;
}

export async function updateAdminProvider(id: string, provider: AdminRequestProvider): Promise<AdminProvider> {
  const response = await adminApi.updateAdminAIProvider({ id, adminRequestProvider: provider });
  return response.data;
}

export async function deleteAdminProvider(id: string): Promise<void> {
  await adminApi.deleteAdminAIProvider({ id });
}

export async function testAdminProvider(id: string): Promise<AdminProviderTestResponse> {
  const response = await adminApi.testAdminAIProvider({ id });
  return response.data;
}

export async function listAdminModels(providerId?: string): Promise<AdminModel[]> {
  const response = await adminApi.listAdminAIModels({ providerId });
  return response.data.items ?? [];
}
