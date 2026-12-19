import type { RawAxiosRequestConfig } from 'axios';
import { FilesApi } from './api/apis/files-api';
import { NodesApi } from './api/apis/nodes-api';
import { UploadsApi } from './api/apis/uploads-api';
import { Configuration } from './api/configuration';
import type { Breadcrumb } from './api/models/breadcrumb';
import type { CreateFolderRequest } from './api/models/create-folder-request';
import type { DownloadResponse } from './api/models/download-response';
import type { FileItem } from './api/models/file-item';
import type { FolderItem } from './api/models/folder-item';
import type { NodeInfo } from './api/models/node-info';
import type { ResponseListing } from './api/models/response-listing';
import type { StartUploadRequest } from './api/models/start-upload-request';
import type { StartUploadResponse } from './api/models/start-upload-response';

const configuration = new Configuration({
  basePath: '/api/v1',
  baseOptions: { withCredentials: true },
});

const nodesApi = new NodesApi(configuration);
const filesApi = new FilesApi(configuration);
const uploadsApi = new UploadsApi(configuration);

export function fileApiError(error: unknown, fallback: string): string {
  if (typeof error === 'object' && error !== null && 'response' in error) {
    const response = (error as { response?: { data?: unknown } }).response;
    const data = response?.data;
    if (typeof data === 'object' && data !== null && 'error' in data) {
      const message = (data as { error?: unknown }).error;
      if (typeof message === 'string' && message.trim()) return message;
    }
  }
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}

export async function getRoot(): Promise<NodeInfo> {
  const response = await nodesApi.getRoot();
  return response.data;
}

export async function createFolder(request: CreateFolderRequest): Promise<FolderItem> {
  const response = await nodesApi.createFolder({ createFolderRequest: request });
  return response.data;
}

export async function getRootNodes(limit?: number, cursor?: string): Promise<ResponseListing> {
  const response = await nodesApi.getRootNodes({ limit, cursor });
  return response.data;
}

export async function listChildren(id: string, limit?: number, cursor?: string): Promise<ResponseListing> {
  const response = await nodesApi.listChildren({ id, limit, cursor });
  return response.data;
}

export async function listAncestors(id: string): Promise<Breadcrumb[]> {
  const response = await nodesApi.listAncestors({ id });
  return response.data;
}

export async function downloadFile(id: string, inline?: boolean): Promise<DownloadResponse> {
  const response = await filesApi.downloadFile({ id, inline });
  return response.data;
}

export async function startUpload(
  request: StartUploadRequest,
  options?: RawAxiosRequestConfig,
): Promise<StartUploadResponse> {
  const response = await filesApi.startUpload({ startUploadRequest: request }, options);
  return response.data;
}

export async function completeUpload(id: string, options?: RawAxiosRequestConfig): Promise<FileItem> {
  const response = await filesApi.completeUpload({ id }, options);
  return response.data;
}

export async function abortUpload(id: string): Promise<void> {
  await uploadsApi.abortUpload({ id });
}

function base64(bytes: Uint8Array): string {
  let binary = '';
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary);
}

async function fileSha256(file: File): Promise<string | undefined> {
  if (!globalThis.crypto?.subtle) return undefined;
  try {
    const digest = await globalThis.crypto.subtle.digest('SHA-256', await file.arrayBuffer());
    return base64(new Uint8Array(digest));
  } catch {
    return undefined;
  }
}

function uploadHeaders(headers?: { [key: string]: Array<string> }): Record<string, string> {
  const result: Record<string, string> = {};
  for (const [name, values] of Object.entries(headers ?? {})) {
    result[name] = Array.isArray(values) ? values.join(', ') : String(values);
  }
  return result;
}

function cancelled(): DOMException {
  return new DOMException('Upload cancelled.', 'AbortError');
}

export async function uploadFile(
  file: File,
  parentId: string,
  name: string,
  signal?: AbortSignal,
): Promise<FileItem> {
  if (signal?.aborted) throw cancelled();
  const sha256 = await fileSha256(file);
  if (signal?.aborted) throw cancelled();

  const session = await startUpload(
    {
      parent_id: parentId,
      name,
      size_bytes: file.size,
      mime_type: file.type || undefined,
      sha256,
    },
    signal ? { signal } : undefined,
  );

  const uploadId = session.upload_id;
  if (!uploadId || !session.url) throw new Error('The server did not return an upload URL.');

  const release = async () => {
    await abortUpload(uploadId).catch(() => undefined);
  };

  if (signal?.aborted) {
    await release();
    throw cancelled();
  }

  try {
    const response = await fetch(session.url, {
      method: session.method || 'PUT',
      headers: uploadHeaders(session.headers),
      body: file,
      signal,
    });
    if (!response.ok) throw new Error(`Upload failed with status ${response.status}.`);
    return await completeUpload(uploadId);
  } catch (error) {
    await release();
    throw error;
  }
}
