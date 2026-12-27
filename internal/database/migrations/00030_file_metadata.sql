-- +goose Up
CREATE TABLE file_metadata
(
    node_id           BIGINT PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    version_id        BIGINT NOT NULL REFERENCES file_versions (id) ON DELETE CASCADE,
    status            TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'ready', 'failed', 'unsupported')),
    metadata          JSONB NOT NULL DEFAULT '{}'::jsonb,
    error             TEXT NOT NULL DEFAULT '',
    extractor_version INTEGER NOT NULL DEFAULT 1,
    extracted_at      TIMESTAMPTZ,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX file_metadata_version_idx ON file_metadata (version_id);
CREATE INDEX file_metadata_status_idx ON file_metadata (status);

-- +goose Down
DROP TABLE file_metadata;
