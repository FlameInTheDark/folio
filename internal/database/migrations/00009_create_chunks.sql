-- +goose Up
CREATE TABLE chunks
(
    id BIGSERIAL PRIMARY KEY,
    version_id BIGINT NOT NULL REFERENCES file_versions(id),
    ordinal INTEGER NOT NULL,
    page INTEGER NOT NULL,
    start_offset INTEGER NOT NULL,
    end_offset INTEGER NOT NULL,
    hash TEXT NOT NULL,
    embedding_model TEXT NOT NULL
);

-- +goose Down
DROP TABLE chunks;
