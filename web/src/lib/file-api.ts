import type { RawAxiosRequestConfig } from 'axios';
import { EditorApi } from './api/apis/editor-api';
import { FilesApi } from './api/apis/files-api';
import { NodesApi } from './api/apis/nodes-api';
import { SearchApi, type SearchApiAiSearchFilesRequest, type SearchApiSearchFilesRequest } from './api/apis/search-api';
import { UploadsApi } from './api/apis/uploads-api';
import { Configuration } from './api/configuration';
import type { Breadcrumb } from './api/models/breadcrumb';
import type { CreateFolderRequest } from './api/models/create-folder-request';
import type { CreateFileRequest } from './api/models/create-file-request';
import type { DownloadResponse } from './api/models/download-response';
import type { FileItem } from './api/models/file-item';
import type { FolderItem } from './api/models/folder-item';
import type { NodeDetails } from './api/models/node-details';
import type { NodeInfo } from './api/models/node-info';
import type { NodeShare } from './api/models/node-share';
import type { RecentFileItem } from './api/models/recent-file-item';
import type { RequestNodeIDs } from './api/models/request-node-ids';
import type { RequestNodeShare } from './api/models/request-node-share';
import type { RequestShareLink } from './api/models/request-share-link';
import type { ShareLink } from './api/models/share-link';
import type { ResponseNodeShares } from './api/models/response-node-shares';
import type { ResponseListing } from './api/models/response-listing';
import type { ResponseSearchFiles } from './api/models/response-search-files';
import type { ResponseTrashListing } from './api/models/response-trash-listing';
import type { FileDescription } from './api/models/file-description';
import type { IngestionPolicy } from './api/models/ingestion-policy';
import type { RequestDescriptionText } from './api/models/request-description-text';
import type { RequestUpdateIngestionPolicy } from './api/models/request-update-ingestion-policy';
import type { EditorCapabilities } from './api/models/editor-capabilities';
import type { RequestOpenWopi } from './api/models/request-open-wopi';
import type { WopiOpenResponse } from './api/models/wopi-open-response';
import type { TextFileResponse } from './api/models/text-file-response';
import type { RequestSaveTextFile } from './api/models/request-save-text-file';
import type { StartUploadRequest } from './api/models/start-upload-request';
import type { StartUploadResponse } from './api/models/start-upload-response';
import type { ArchiveStructureResponse } from './api/models/archive-structure-response';
import type { FileMetadataResponse } from './api/models/file-metadata-response';

const configuration = new Configuration({
  basePath: '/api/v1',
  baseOptions: { withCredentials: true },
});

const nodesApi = new NodesApi(configuration);
const editorApi = new EditorApi(configuration);
const filesApi = new FilesApi(configuration);
const searchApi = new SearchApi(configuration);
const uploadsApi = new UploadsApi(configuration);

export function fileApiError(error: unknown, fallback: string): string {
  if (typeof error === 'object' && error !== null && 'response' in error) {
    const response = (error as { response?: { data?: unknown } }).response;
    const data = response?.data;
    if (data && typeof data === 'object') {
      const record = data as { error?: unknown; Error?: unknown };
      const message = record.error ?? record.Error;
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

export async function createFile(request: CreateFileRequest): Promise<FileItem> {
  const response = await filesApi.createFile({ createFileRequest: request });
  return response.data;
}

export async function getArchiveStructure(id: string): Promise<ArchiveStructureResponse> {
  const response = await filesApi.getFileArchiveStructure({ id });
  return response.data;
}

export async function getFileMetadata(id: string): Promise<FileMetadataResponse> {
  const response = await filesApi.getFileMetadata({ id });
  return response.data;
}

export async function refreshFileMetadata(id: string): Promise<FileMetadataResponse> {
  const response = await filesApi.refreshFileMetadata({ id });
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

export async function getFilesByIDs(ids: string[]): Promise<FileItem[]> {
  const request: RequestNodeIDs = { ids };
  const response = await nodesApi.getFilesByIDs({ requestNodeIDs: request });
  return response.data;
}

export async function getFoldersByIDs(ids: string[]): Promise<FolderItem[]> {
  const request: RequestNodeIDs = { ids };
  const response = await nodesApi.getFoldersByIDs({ requestNodeIDs: request });
  return response.data;
}

export async function listRecentFiles(): Promise<RecentFileItem[]> {
  const response = await nodesApi.listRecentFiles();
  return response.data;
}

export async function recordRecentFile(id: string): Promise<void> {
  await nodesApi.recordRecentFile({ id });
}

export async function listFavoriteFolders(): Promise<FolderItem[]> {
  const response = await nodesApi.listFavoriteFolders();
  return response.data;
}

export async function addFavoriteFolder(id: string): Promise<void> {
  await nodesApi.addFavoriteFolder({ id });
}

export async function removeFavoriteFolder(id: string): Promise<void> {
  await nodesApi.removeFavoriteFolder({ id });
}

export async function listStarredNodes(): Promise<ResponseListing> {
  const response = await nodesApi.listStarredNodes();
  return response.data;
}

export async function addStarredNode(id: string): Promise<void> {
  await nodesApi.addStarredNode({ id });
}

export async function removeStarredNode(id: string): Promise<void> {
  await nodesApi.removeStarredNode({ id });
}

export async function searchFiles(params: SearchApiSearchFilesRequest = {}): Promise<ResponseSearchFiles> {
  const response = await searchApi.searchFiles(params);
  return response.data;
}

export async function aiSearchFiles(params: SearchApiAiSearchFilesRequest): Promise<ResponseSearchFiles> {
  const response = await searchApi.aiSearchFiles(params);
  return response.data;
}

export async function listTrash(limit = 100, cursor?: string): Promise<ResponseTrashListing> {
  const response = await nodesApi.listTrash({ limit, cursor });
  return response.data;
}

export async function trashNodes(ids: string[]): Promise<void> {
  const request: RequestNodeIDs = { ids };
  await nodesApi.trashNodes({ requestNodeIDs: request });
}

export async function restoreNodes(ids: string[]): Promise<void> {
  const request: RequestNodeIDs = { ids };
  await nodesApi.restoreNodes({ requestNodeIDs: request });
}

export async function purgeNodes(ids: string[]): Promise<void> {
  const request: RequestNodeIDs = { ids };
  await nodesApi.purgeNodes({ requestNodeIDs: request });
}

export async function indexFile(id: string): Promise<void> {
  await filesApi.indexFile({ id });
}

export async function reindexFiles(): Promise<void> {
  await filesApi.reindexFiles();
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
  indexForSearch = true,
  generateDescription?: boolean,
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
      index_for_search: indexForSearch,
      ...(generateDescription === undefined ? {} : { generate_description: generateDescription }),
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

export async function getNodeDetails(id: string): Promise<NodeDetails> {
  const response = await nodesApi.getNode({ id });
  return response.data;
}

export async function listSharedNodes(): Promise<NodeDetails[]> {
  const response = await nodesApi.listSharedNodes();
  return response.data.items ?? [];
}

export async function getNodeShares(id: string): Promise<ResponseNodeShares> {
  const response = await nodesApi.listNodeShares({ id });
  return response.data;
}

export async function shareNode(id: string, email: string, role: 'viewer' | 'editor'): Promise<NodeShare> {
  const payload: RequestNodeShare = { email, role };
  const response = await nodesApi.upsertNodeShare({ id, requestNodeShare: payload });
  return response.data;
}

export async function removeNodeShare(id: string, userId: string): Promise<void> {
  await nodesApi.removeNodeShare({ id, userId });
}

export async function listNodeShareLinks(id: string): Promise<ShareLink[]> {
  const response = await nodesApi.listNodeShareLinks({ id });
  return response.data.items ?? [];
}

export async function createNodeShareLink(
  id: string,
  mode: 'everyone' | 'permitted',
  ttlSeconds: number,
): Promise<ShareLink> {
  const payload: RequestShareLink = { mode, ttl_seconds: ttlSeconds };
  const response = await nodesApi.createNodeShareLink({ id, requestShareLink: payload });
  return response.data;
}

export async function deleteNodeShareLink(id: string, linkId: string): Promise<void> {
  await nodesApi.deleteNodeShareLink({ id, linkId });
}

export async function getFileDescription(id: string): Promise<FileDescription> {
  const response = await nodesApi.getFileDescription({ id });
  return response.data;
}

export async function updateUserDescription(id: string, text: string): Promise<FileDescription> {
  const payload: RequestDescriptionText = { text };
  const response = await nodesApi.updateUserDescription({ id, requestDescriptionText: payload });
  return response.data;
}

export async function editAIDescription(id: string, text: string): Promise<FileDescription> {
  const payload: RequestDescriptionText = { text };
  const response = await nodesApi.editAIDescription({ id, requestDescriptionText: payload });
  return response.data;
}

export async function deleteAIDescription(id: string): Promise<FileDescription> {
  const response = await nodesApi.deleteAIDescription({ id });
  return response.data;
}

export async function regenerateAIDescription(id: string): Promise<FileDescription> {
  const response = await nodesApi.regenerateAIDescription({ id });
  return response.data;
}

export async function getIngestionPolicy(id: string): Promise<IngestionPolicy> {
  const response = await nodesApi.getIngestionPolicy({ id });
  return response.data;
}

export async function updateIngestionPolicy(
  id: string,
  payload: RequestUpdateIngestionPolicy,
): Promise<IngestionPolicy> {
  const response = await nodesApi.updateIngestionPolicy({ id, requestUpdateIngestionPolicy: payload });
  return response.data;
}

export async function getEditorCapabilities(): Promise<EditorCapabilities> {
  const response = await editorApi.getEditorCapabilities();
  return response.data;
}

export async function openWopi(id: string, mode: 'view' | 'edit'): Promise<WopiOpenResponse> {
  const payload: RequestOpenWopi = { mode };
  const response = await editorApi.openWopi({ id, requestOpenWopi: payload });
  return response.data;
}

export async function getTextFile(id: string): Promise<TextFileResponse> {
  const response = await filesApi.getTextFile({ id });
  return response.data;
}

export async function saveTextFile(id: string, content: string, version: string): Promise<TextFileResponse> {
  const payload: RequestSaveTextFile = { content, version };
  const response = await filesApi.saveTextFile({ id, requestSaveTextFile: payload });
  return response.data;
}
