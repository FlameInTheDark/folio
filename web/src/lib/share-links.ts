import { ShareLinksApi } from './api/apis/share-links-api';
import { Configuration } from './api/configuration';
import type { PublicShare } from './api/models/public-share';
import type { ResponseListing } from './api/models/response-listing';
import type { ShareLinkDownloadResponse } from './api/models/share-link-download-response';

const configuration = new Configuration({
  basePath: '/api/v1',
  baseOptions: { withCredentials: true },
});

const shareLinksApi = new ShareLinksApi(configuration);

export type { PublicShare, ResponseListing, ShareLinkDownloadResponse };

export function shareLinkErrorStatus(error: unknown): number | undefined {
  return (error as { response?: { status?: number } })?.response?.status;
}

export function shareLinkApiError(error: unknown, fallback: string): string {
  if (typeof error === 'object' && error !== null && 'response' in error) {
    const response = (error as { response?: { status?: number; data?: unknown } }).response;
    const data = response?.data;
    if (typeof data === 'object' && data !== null) {
      const record = data as { error?: unknown; Error?: unknown };
      const message = record.error ?? record.Error;
      if (typeof message === 'string' && message.trim()) return message;
    }
    if (response?.status === 404) return 'This share link does not exist.';
    if (response?.status === 410) return 'This share link has expired.';
    if (response?.status === 403) return 'You do not have access to this shared item.';
    if (response?.status === 401) return 'Sign in to view this shared item.';
  }
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

export async function resolveShareLink(token: string): Promise<PublicShare> {
  const response = await shareLinksApi.resolveShareLink({ token });
  return response.data;
}

export async function listShareLinkChildren(
  token: string,
  id: string,
  limit?: number,
  cursor?: string,
): Promise<ResponseListing> {
  const response = await shareLinksApi.listShareLinkChildren({ token, id, limit, cursor });
  return response.data;
}

export async function downloadShareLinkFile(
  token: string,
  id: string,
  inline = false,
): Promise<ShareLinkDownloadResponse> {
  const response = await shareLinksApi.downloadShareLinkFile({ token, id, inline });
  return response.data;
}
