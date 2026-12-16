-- +goose Up
CREATE TABLE file_versions
(
    id BIGSERIAL PRIMARY KEY,
    node_id BIGINT NOT NULL REFERENCES nodeS(id),
    blob_id BIGINT NOT NULL REFERENCES blobS(id),
    ingest_profile_id BIGINT NOT NULL REFERENCES ingest_profiles(id),
    version_no INTEGER NOT NULL,
    index_status TEXT,
    created_by BIGINT NOT NULL REFERENCES users(id),
    updated_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE file_versions;
