import { ChatApi } from './api/apis/chat-api';
import { Configuration } from './api/configuration';
import type {
  ChatConversation,
  ChatConversationDetail,
  ChatRequestSearch,
  ChatTurn,
  RequestHistoryTurn,
  RequestMessage,
  RequestRename,
  RequestScope,
  ResponseConfirmation,
  ToolConfirmation,
} from './api/models';
import type { ResponseChatStatus } from './api/models/response-chat-status';

const chatApi = new ChatApi(
  new Configuration({
    basePath: '/api/v1',
    baseOptions: { withCredentials: true },
  }),
);

export type ChatStatus = ResponseChatStatus;
export type { ChatConversation, ChatConversationDetail, ChatRequestSearch, ChatTurn, RequestHistoryTurn, RequestMessage, RequestScope, ResponseConfirmation, ToolConfirmation };

export interface ChatStreamMeta {
  conversation_id?: string;
  turn_id?: string;
  title?: string;
  mode?: string;
  persisted?: boolean;
}

export interface ChatStreamStatus {
  stage?: string;
}

export interface ChatStreamToolEvent {
  id?: string;
  name?: string;
  arguments?: Record<string, string>;
  status?: string;
  summary?: string;
  confirmation?: ToolConfirmation;
}

export interface ChatStreamDone {
  turn?: ChatTurn;
}

export interface ChatStreamErrorEvent {
  error?: string;
}

export interface ChatStreamHandlers {
  onMeta?: (event: ChatStreamMeta) => void;
  onStatus?: (event: ChatStreamStatus) => void;
  onToolCall?: (event: ChatStreamToolEvent) => void;
  onToolResult?: (event: ChatStreamToolEvent) => void;
  onToken?: (event: { text?: string }) => void;
  onDone?: (event: ChatStreamDone) => void;
  onError?: (event: ChatStreamErrorEvent) => void;
}

export async function getChatStatus(): Promise<ChatStatus> {
  const response = await chatApi.getChatStatus();
  return response.data;
}

export async function listChatConversations(limit = 50, mode?: 'files' | 'chat'): Promise<ChatConversation[]> {
  const response = await chatApi.listChatConversations({ limit, mode });
  return response.data.items ?? [];
}

export async function getChatConversation(id: string): Promise<ChatConversationDetail> {
  const response = await chatApi.getChatConversation({ id });
  return response.data;
}

export async function renameChatConversation(id: string, title: string): Promise<ChatConversation> {
  const request: RequestRename = { title };
  const response = await chatApi.renameChatConversation({ id, requestRename: request });
  return response.data;
}

export async function deleteChatConversation(id: string): Promise<void> {
  await chatApi.deleteChatConversation({ id });
}

export async function deleteAllChatConversations(): Promise<void> {
  await chatApi.deleteAllChatConversations();
}

export async function searchChatFiles(request: ChatRequestSearch): Promise<ChatTurn> {
  const response = await chatApi.searchChatFiles({
    conversationId: request.conversation_id,
    fileId: request.file_id,
    folderId: request.folder_id,
    question: request.question,
    reference: request.reference,
  });
  return response.data;
}

export function chatApiError(error: unknown, fallback: string): string {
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

export class ChatBusyError extends Error {}

async function responseError(response: Response): Promise<Error> {
  if (response.status === 409) return new ChatBusyError('Another answer is still being written in this chat.');
  try {
    const data = (await response.json()) as { error?: unknown };
    if (typeof data.error === 'string' && data.error.trim()) {
      return new Error(data.error);
    }
  } catch {
    /* Fall through to the generic status message. */
  }
  return new Error(`Request failed with status ${response.status}.`);
}

function dispatchSSEBlock(
  block: string,
  handlers: ChatStreamHandlers,
): void {
  let eventName = 'message';
  const dataLines: string[] = [];
  for (const rawLine of block.split('\n')) {
    const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine;
    if (!line || line.startsWith(':')) continue;
    const colon = line.indexOf(':');
    const field = colon >= 0 ? line.slice(0, colon) : line;
    let value = colon >= 0 ? line.slice(colon + 1) : '';
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') {
      eventName = value;
    } else if (field === 'data') {
      dataLines.push(value);
    }
  }
  if (!dataLines.length) return;
  let data: unknown;
  try {
    data = JSON.parse(dataLines.join('\n'));
  } catch {
    return;
  }
  switch (eventName) {
    case 'meta':
      handlers.onMeta?.(data as ChatStreamMeta);
      break;
    case 'status':
      handlers.onStatus?.(data as ChatStreamStatus);
      break;
    case 'tool_call':
      handlers.onToolCall?.(data as ChatStreamToolEvent);
      break;
    case 'tool_result':
      handlers.onToolResult?.(data as ChatStreamToolEvent);
      break;
    case 'token':
      handlers.onToken?.(data as { text?: string });
      break;
    case 'done':
      handlers.onDone?.(data as ChatStreamDone);
      break;
    case 'error':
      handlers.onError?.(data as ChatStreamErrorEvent);
      break;
    default:
      break;
  }
}

export async function resolveChatConfirmation(id: string, action: 'confirm' | 'cancel'): Promise<ResponseConfirmation> {
  const response = await chatApi.resolveChatConfirmation({ id, requestConfirmation: { action } });
  return response.data;
}

export async function streamChatMessage(
  request: RequestMessage,
  handlers: ChatStreamHandlers,
  signal?: AbortSignal,
): Promise<void> {
  const response = await fetch('/api/v1/chat/messages', {
    method: 'POST',
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    },
    body: JSON.stringify(request),
    signal,
  });
  if (!response.ok) {
    throw await responseError(response);
  }
  if (!response.body) {
    throw new Error('The response stream is unavailable.');
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer = (buffer + decoder.decode(value, { stream: true })).replace(/\r\n/g, '\n');
      let boundary = buffer.indexOf('\n\n');
      while (boundary >= 0) {
        const block = buffer.slice(0, boundary);
        buffer = buffer.slice(boundary + 2);
        if (block.trim()) dispatchSSEBlock(block, handlers);
        boundary = buffer.indexOf('\n\n');
      }
    }
    buffer += decoder.decode();
    buffer = buffer.replace(/\r\n/g, '\n');
    if (buffer.trim()) {
      for (const block of buffer.split('\n\n')) {
        if (block.trim()) dispatchSSEBlock(block, handlers);
      }
    }
  } finally {
    reader.releaseLock();
  }
}

