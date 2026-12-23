-- +goose Up
ALTER TABLE folder_policies
    ADD COLUMN generate_descriptions BOOLEAN;

ALTER TABLE file_versions
    ADD COLUMN generate_description BOOLEAN;

ALTER TABLE upload_sessions
    ADD COLUMN generate_description BOOLEAN;

CREATE TABLE file_descriptions
(
    node_id                     BIGINT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    user_description            TEXT NOT NULL DEFAULT '',
    user_description_updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    user_description_updated_at TIMESTAMPTZ,
    ai_description              TEXT NOT NULL DEFAULT '',
    ai_status                   TEXT NOT NULL DEFAULT 'none'
        CHECK (ai_status IN ('none', 'pending', 'processing', 'ready', 'failed', 'skipped')),
    ai_error                    TEXT NOT NULL DEFAULT '',
    ai_model                    TEXT NOT NULL DEFAULT '',
    ai_version_id               BIGINT REFERENCES file_versions(id) ON DELETE SET NULL,
    ai_generated_at             TIMESTAMPTZ,
    ai_edited                   BOOLEAN NOT NULL DEFAULT FALSE,
    ai_dismissed                BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX file_descriptions_ai_version_idx ON file_descriptions (ai_version_id);

CREATE TABLE wopi_locks
(
    node_id    BIGINT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    lock_id    TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX wopi_locks_expires_idx ON wopi_locks (expires_at);

-- +goose Down
DROP TABLE wopi_locks;
DROP TABLE file_descriptions;
ALTER TABLE upload_sessions DROP COLUMN IF EXISTS generate_description;
ALTER TABLE file_versions DROP COLUMN IF EXISTS generate_description;
ALTER TABLE folder_policies DROP COLUMN IF EXISTS generate_descriptions;
