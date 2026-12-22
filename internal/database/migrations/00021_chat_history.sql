-- +goose Up
CREATE TABLE ai_conversations
(
    id         BIGINT PRIMARY KEY,
    owner_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title      TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ai_conversations_owner_updated_idx
    ON ai_conversations (owner_id, updated_at DESC, id DESC);

CREATE TABLE ai_turns
(
    id              BIGINT PRIMARY KEY,
    conversation_id BIGINT NOT NULL REFERENCES ai_conversations(id) ON DELETE CASCADE,
    ordinal         INTEGER NOT NULL,
    mode            TEXT NOT NULL CHECK (mode IN ('files', 'chat')),
    question        TEXT NOT NULL,
    scope           JSONB NOT NULL DEFAULT '{}'::jsonb,
    status          TEXT NOT NULL DEFAULT 'streaming'
        CHECK (status IN ('streaming', 'completed', 'failed', 'cancelled')),
    answer          TEXT NOT NULL DEFAULT '',
    error           TEXT NOT NULL DEFAULT '',
    results         JSONB NOT NULL DEFAULT '[]'::jsonb,
    citations       JSONB NOT NULL DEFAULT '[]'::jsonb,
    tool_calls      JSONB NOT NULL DEFAULT '[]'::jsonb,
    model           TEXT NOT NULL DEFAULT '',
    usage           JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ai_turns_conversation_ordinal_key UNIQUE (conversation_id, ordinal)
);

CREATE INDEX ai_turns_conversation_ordinal_idx
    ON ai_turns (conversation_id, ordinal);

-- +goose Down
DROP TABLE ai_turns;
DROP TABLE ai_conversations;
