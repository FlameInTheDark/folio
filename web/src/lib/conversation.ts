import { useCallback, useEffect, useRef, useState } from 'react';
import { localTimezone } from './calendar';
import {
  ChatBusyError,
  chatApiError,
  getChatConversation,
  searchChatFiles,
  streamChatMessage,
  type ChatStreamToolEvent,
  type ChatTurn,
  type RequestHistoryTurn,
  type RequestScope,
  type ToolConfirmation,
} from './chat';
import { fileItemToItem, makeId, type Item } from './files';

export type Mode = 'files' | 'chat';

/** A turn plus what only matters while it is on screen. */
export interface ThreadTurn extends ChatTurn {
  key: string;
  stage?: string;
  startedAt?: number;
}

export function displaySearchQuestion(question: string, reference?: File): string {
  const trimmed = question.trim();
  if (!reference) return trimmed;
  const name = reference.name.trim() || 'reference file';
  return trimmed ? `${trimmed} (reference: ${name})` : `Similar to ${name}`;
}

/** How often, and for how long, to wait for an answer that was just stopped to wind down on the server. */
const BUSY_RETRY_MS = 700;
const BUSY_RETRIES = 10;

export function scopeToItem(scope?: ChatTurn['scope']): Item | undefined {
  if (!scope?.node_id) return undefined;
  const file = scope.kind === 'file';
  return {
    id: scope.node_id,
    name: scope.name || (file ? 'Selected file' : 'Selected folder'),
    parent: '',
    size: 0,
    owner: 'me',
    modified: 0,
    color: file ? undefined : 'apricot',
    icon: file ? undefined : 'folder',
    remote: true,
  };
}

export function snapshotToItem(file: NonNullable<ChatTurn['results']>[number], previous?: Item): Item {
  const item = fileItemToItem(
    {
      id: file.id,
      name: file.name,
      size_bytes: file.size_bytes,
      mime_type: file.mime_type,
      index_status: file.index_status as never,
      modified_at: file.uploaded_at,
    },
    previous?.parent ?? '',
    previous,
  );
  return file.timestamp_seconds === undefined ? item : { ...item, searchTimestamp: file.timestamp_seconds };
}

function requestScope(scope?: Item): RequestScope | undefined {
  if (!scope) return undefined;
  return scope.color ? { folder_id: scope.id } : { file_id: scope.id };
}

function savedId(id?: string) {
  return id && id !== '0' ? id : undefined;
}

function mergeTool(turn: ThreadTurn, event: ChatStreamToolEvent, status: string): ThreadTurn {
  const tools = [...(turn.tool_calls ?? [])];
  const index = tools.findIndex((tool) => tool.id === event.id);
  const entry = {
    ...(index >= 0 ? tools[index] : {}),
    id: event.id,
    name: event.name,
    ...(event.arguments ? { arguments: event.arguments } : {}),
    ...(event.confirmation ? { confirmation: event.confirmation } : {}),
    status: event.status || status,
    summary: event.summary ?? (index >= 0 ? tools[index].summary : undefined),
  };
  if (index >= 0) tools[index] = entry;
  else tools.push(entry);
  return { ...turn, tool_calls: tools };
}

export function useConversation({
  saveHistory,
  onFiles,
  onChanged,
}: {
  saveHistory: boolean;
  /** Called with files that came up, so menus and previews can work with them. */
  onFiles: (files: NonNullable<ChatTurn['results']>) => void;
  /** Called when the saved history may have changed. */
  onChanged: () => void;
}) {
  const [turns, setTurns] = useState<ThreadTurn[]>([]);
  const [conversationId, setConversationId] = useState<string | undefined>();
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(false);
  const turnsRef = useRef(turns);
  turnsRef.current = turns;
  const idRef = useRef<string | undefined>(undefined);
  const controller = useRef<AbortController | null>(null);
  /** Bumped whenever the thread is replaced, so late replies to the old one are ignored. */
  const run = useRef(0);
  const callbacks = useRef({ saveHistory, onFiles, onChanged });
  callbacks.current = { saveHistory, onFiles, onChanged };

  const setId = useCallback((id?: string) => {
    idRef.current = id;
    setConversationId(id);
  }, []);

  const abandon = useCallback(() => {
    run.current += 1;
    controller.current?.abort();
    controller.current = null;
    setBusy(false);
  }, []);

  useEffect(() => () => controller.current?.abort(), []);

  const reset = useCallback(() => {
    abandon();
    setTurns([]);
    setId(undefined);
    setLoading(false);
  }, [abandon, setId]);

  const load = useCallback(
    async (id: string): Promise<ChatTurn[]> => {
      abandon();
      const current = run.current;
      setId(id);
      setTurns([]);
      setLoading(true);
      try {
        const detail = await getChatConversation(id);
        if (run.current !== current) return [];
        const loaded = detail.turns ?? [];
        for (const turn of loaded) callbacks.current.onFiles([...(turn.results ?? []), ...(turn.citations ?? [])]);
        setTurns(loaded.map((turn) => ({ ...turn, key: turn.id ?? makeId() })));
        return loaded;
      } catch (error) {
        if (run.current === current) setId(undefined);
        throw error;
      } finally {
        if (run.current === current) setLoading(false);
      }
    },
    [abandon, setId],
  );

  const send = useCallback(
    async (question: string, options: { mode: Mode; scope?: Item; reference?: File }) => {
      const current = ++run.current;
      const live = () => run.current === current;
      const key = makeId();
      const abort = new AbortController();
      controller.current = abort;
      const history = turnsRef.current;
      const { mode, scope, reference } = options;
      const shownQuestion = mode === 'files' ? displaySearchQuestion(question, reference) : question;

      const patch = (update: (turn: ThreadTurn) => ThreadTurn) => {
        if (live()) setTurns((list) => list.map((turn) => (turn.key === key ? update(turn) : turn)));
      };
      const finish = (turn: ChatTurn) => {
        callbacks.current.onFiles([...(turn.results ?? []), ...(turn.citations ?? [])]);
        patch((existing) => ({ ...existing, ...turn, question: turn.question || existing.question, stage: undefined }));
        if (live() && savedId(turn.conversation_id)) setId(turn.conversation_id);
      };
      const fail = (message: string) =>
        patch((turn) => (turn.status === 'streaming' ? { ...turn, status: 'failed', error: message } : turn));

      setTurns((list) => [
        ...list,
        {
          key,
          mode,
          question: shownQuestion,
          scope: scope && { node_id: scope.id, kind: scope.color ? 'folder' : 'file', name: scope.name },
          status: 'streaming',
          startedAt: Date.now(),
        },
      ]);
      setBusy(true);

      // Tokens arrive faster than the screen refreshes, so they are drawn once per frame.
      let pending = '';
      let frame = 0;
      const flush = () => {
        cancelAnimationFrame(frame);
        frame = 0;
        if (!pending) return;
        const text = pending;
        pending = '';
        patch((turn) => ({ ...turn, answer: (turn.answer ?? '') + text }));
      };

      const request = {
        conversation_id: idRef.current,
        question,
        scope: requestScope(scope),
        timezone: localTimezone(),
      };

      try {
        if (mode === 'files') {
          const turn = await searchChatFiles({
            conversation_id: request.conversation_id,
            question: request.question,
            folder_id: scope?.color ? scope.id : undefined,
            file_id: scope && !scope.color ? scope.id : undefined,
            reference,
          });
          if (live()) finish(turn);
          return;
        }
        // Without saved history the server knows nothing of earlier turns, so they go along.
        const earlier = callbacks.current.saveHistory
          ? undefined
          : history
              .filter((turn) => turn.status === 'completed')
              .map<RequestHistoryTurn>(({ mode, question, answer, results, citations, tool_calls }) => ({
                mode,
                question,
                answer,
                results,
                citations,
                ...(tool_calls?.length ? { tool_calls } : {}),
              }));
        for (let attempt = 0; ; attempt++) {
          try {
            await streamChatMessage(
              { ...request, history: earlier },
              {
                onMeta: (meta) => {
                  if (live() && meta.persisted && savedId(meta.conversation_id)) {
                    setId(meta.conversation_id);
                    callbacks.current.onChanged();
                  }
                },
                onStatus: (event) => patch((turn) => ({ ...turn, stage: event.stage })),
                onToken: (event) => {
                  pending += event.text ?? '';
                  if (!frame) frame = requestAnimationFrame(flush);
                },
                onToolCall: (event) => {
                  flush();
                  patch((turn) => mergeTool(turn, event, 'running'));
                },
                onToolResult: (event) => patch((turn) => mergeTool(turn, event, 'ok')),
                onError: (event) => {
                  flush();
                  fail(event.error || 'Unable to generate a response.');
                },
                onDone: (event) => {
                  flush();
                  if (event.turn) finish(event.turn);
                },
              },
              abort.signal,
            );
            break;
          } catch (error) {
            if (!(error instanceof ChatBusyError) || attempt >= BUSY_RETRIES || abort.signal.aborted) throw error;
            await new Promise((resolve) => window.setTimeout(resolve, BUSY_RETRY_MS));
            if (abort.signal.aborted) throw new DOMException('Stopped', 'AbortError');
          }
        }
        flush();
        fail('The answer was interrupted.');
      } catch (error) {
        flush();
        if (error instanceof DOMException && error.name === 'AbortError')
          patch((turn) => (turn.status === 'streaming' ? { ...turn, status: 'cancelled' } : turn));
        else
          fail(
            chatApiError(
              error,
              mode === 'files' ? 'Could not search your files.' : 'Could not get an answer.',
            ),
          );
      } finally {
        flush();
        if (live()) {
          setBusy(false);
          controller.current = null;
        }
        callbacks.current.onChanged();
      }
    },
    [setId],
  );

  const stop = useCallback(() => controller.current?.abort(), []);

  /** Takes a failed or stopped turn off the screen before asking again. */
  const drop = useCallback((key: string) => setTurns((list) => list.filter((turn) => turn.key !== key)), []);

  const updateConfirmation = useCallback(
    (turnKey: string, confirmation: ToolConfirmation, summary?: string, toolStatus?: string) => {
      if (!confirmation.id) return;
      setTurns((list) =>
        list.map((turn) => {
          if (turn.key !== turnKey) return turn;
          return {
            ...turn,
            tool_calls: (turn.tool_calls ?? []).map((tool) => {
              if (tool.confirmation?.id !== confirmation.id) return tool;
              return {
                ...tool,
                summary: summary ?? tool.summary,
                status: toolStatus ?? (confirmation.status === 'failed' ? 'error' : 'ok'),
                confirmation,
                error: confirmation.status === 'failed' ? confirmation.message : undefined,
              };
            }),
          };
        }),
      );
    },
    [],
  );

  return { turns, conversationId, idRef, busy, loading, send, stop, reset, load, drop, updateConfirmation };
}
