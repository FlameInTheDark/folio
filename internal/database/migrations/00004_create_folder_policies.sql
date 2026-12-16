-- +goose Up
CREATE TYPE ingest_mode AS ENUM('ingerit', 'off', 'manual', 'auto');

CREATE TABLE folder_policies
(
    node_id BIGINT PRIMARY KEY,
    mode ingest_mode NOT NULL,
    ingest_profile_id BIGINT NOT NULL REFERENCES ingest_profiles(id),
    retention_days INTEGER,
    max_file_size BIGINT,
    allowed_mimes TEXT
);

-- +goose Down
DROP TABLE folder_policies;
DROP TYPE ingest_mode;

