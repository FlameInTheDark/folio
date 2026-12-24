-- name: CreateConversation :one
INSERT INTO ai_conversations (id, owner_id, title)
VALUES (@id::bigint, @owner_id::bigint, @title::text)
RETURNING *;

-- name: GetConversationForOwner :one
SELECT *
FROM ai_conversations
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint;

-- name: GetConversationForUpdate :one
SELECT *
FROM ai_conversations
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint
FOR UPDATE;

-- name: ListConversations :many
SELECT c.id, c.owner_id, c.title, c.created_at, c.updated_at,
       COALESCE((
           SELECT t.mode
           FROM ai_turns t
           WHERE t.conversation_id = c.id
           ORDER BY t.ordinal ASC
           LIMIT 1
       ), 'chat')::text AS mode,
       COALESCE((
           SELECT t.question
           FROM ai_turns t
           WHERE t.conversation_id = c.id
           ORDER BY t.ordinal DESC
           LIMIT 1
       ), '')::text AS last_question,
       COALESCE((
           SELECT COUNT(*)
           FROM ai_turns t
           WHERE t.conversation_id = c.id
       ), 0)::bigint AS turn_count
FROM ai_conversations c
WHERE c.owner_id = @owner_id::bigint
  AND (
      @mode::text = ''
      OR COALESCE((
          SELECT t.mode
          FROM ai_turns t
          WHERE t.conversation_id = c.id
          ORDER BY t.ordinal ASC
          LIMIT 1
      ), 'chat')::text = @mode::text
  )
ORDER BY c.updated_at DESC, c.id DESC
LIMIT @page_size::int;

-- name: GetConversationFirstTurnMode :one
SELECT COALESCE((
    SELECT t.mode
    FROM ai_turns t
    WHERE t.conversation_id = @conversation_id::bigint
    ORDER BY t.ordinal ASC
    LIMIT 1
), '')::text AS mode;

-- name: UpdateConversationTitle :one
UPDATE ai_conversations
SET title = @title::text,
    updated_at = now()
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint
RETURNING *;

-- name: SetConversationTitleIfEmpty :exec
UPDATE ai_conversations
SET title = @title::text,
    updated_at = now()
WHERE id = @id::bigint
  AND title = '';

-- name: TouchConversation :exec
UPDATE ai_conversations
SET updated_at = now()
WHERE id = @id::bigint;

-- name: DeleteConversation :execrows
DELETE FROM ai_conversations
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint;

-- name: DeleteUserConversations :exec
DELETE FROM ai_conversations
WHERE owner_id = @owner_id::bigint;

-- name: HasStreamingTurn :one
SELECT EXISTS (
    SELECT 1
    FROM ai_turns
    WHERE conversation_id = @conversation_id::bigint
      AND status = 'streaming'
) AS streaming;

-- name: GetNextTurnOrdinal :one
SELECT (COALESCE(MAX(ordinal), -1) + 1)::int AS ordinal
FROM ai_turns
WHERE conversation_id = @conversation_id::bigint;

-- name: CreateTurn :one
INSERT INTO ai_turns (
    id, conversation_id, ordinal, mode, question, scope, status, model
)
VALUES (
    @id::bigint, @conversation_id::bigint, @ordinal::int, @mode::text,
    @question::text, @scope::jsonb, @status::text, @model::text
)
RETURNING *;

-- name: GetTurn :one
SELECT *
FROM ai_turns
WHERE id = @id::bigint;

-- name: ListTurns :many
SELECT *
FROM ai_turns
WHERE conversation_id = @conversation_id::bigint
ORDER BY ordinal ASC;

-- name: FinishTurn :one
UPDATE ai_turns
SET status = @status::text,
    answer = @answer::text,
    error = @error::text,
    results = @results::jsonb,
    citations = @citations::jsonb,
    tool_calls = @tool_calls::jsonb,
    usage = @usage::jsonb,
    updated_at = now()
WHERE id = @id::bigint
RETURNING *;

-- name: UpdateTurnToolCalls :one
UPDATE ai_turns
SET tool_calls = @tool_calls::jsonb
WHERE id = @id::bigint
RETURNING *;

-- name: FailAllStreamingTurns :exec
UPDATE ai_turns
SET status = 'failed',
    error = 'interrupted',
    updated_at = now()
WHERE status = 'streaming';
