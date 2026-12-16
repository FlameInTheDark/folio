-- +goose Up
CREATE TABLE blobs (
    id BIGSERIAL PRIMARY KEY,
    s3_key TEXT UNIQUE NOT NULL,
    sha256 TEXT NOT NULL,
    size_bytes BIGINT NOT NULL,
    mime_type TEXT NOT NULL
);

-- +goose Down
DROP TABLE blobs;
