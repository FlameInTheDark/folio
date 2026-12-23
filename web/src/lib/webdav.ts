import { WebdavApi } from './api/apis/webdav-api';
import { Configuration } from './api/configuration';
import type { CreateCredentialRequest, CreateCredentialResponse, CredentialItem, StatusResponse } from './api/models';

const configuration = new Configuration({
  basePath: '/api/v1',
  baseOptions: { withCredentials: true },
});
const webdavApi = new WebdavApi(configuration);

export type WebDAVStatus = StatusResponse;
export type WebDAVCredential = CredentialItem;
export type WebDAVCreateResult = CreateCredentialResponse;

export function webdavApiError(error: unknown, fallback: string): string {
  if (typeof error === 'object' && error !== null && 'response' in error) {
    const data = (error as { response?: { data?: unknown } }).response?.data;
    if (typeof data === 'object' && data !== null) {
      const record = data as { error?: unknown; Error?: unknown };
      const message = record.error ?? record.Error;
      if (typeof message === 'string' && message.trim()) return message;
    }
  }
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

export async function getWebDAVStatus(): Promise<WebDAVStatus> {
  return (await webdavApi.getWebDAVStatus()).data;
}

export async function listWebDAVCredentials(): Promise<WebDAVCredential[]> {
  return (await webdavApi.listWebDAVCredentials()).data.items ?? [];
}

export async function createWebDAVCredential(request: CreateCredentialRequest): Promise<WebDAVCreateResult> {
  return (await webdavApi.createWebDAVCredential({ createCredentialRequest: request })).data;
}

export async function deleteWebDAVCredential(id: string): Promise<void> {
  await webdavApi.deleteWebDAVCredential({ id });
}
