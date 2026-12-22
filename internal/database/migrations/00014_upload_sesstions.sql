-- +goose Up
ALTER TABLE upload_sessions
    ADD COLUMN created_by BIGINT NOT NULL REFERENCES users(id),
    ADD COLUMN mime_type  TEXT NOT NULL DEFAULT 'application/octet-stream',
    ADD COLUMN overwrite  BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN node_id    BIGINT REFERENCES nodes(id),
    ALTER COLUMN s3_upload_id DROP NOT NULL;

ALTER TABLE blobs ALTER COLUMN sha256 DROP NOT NULL;

-- +goose Down
ALTER TABLE blobs ALTER COLUMN sha256 SET NOT NULL;

ALTER TABLE upload_sessions
    ALTER COLUMN s3_upload_id SET NOT NULL,
    DROP COLUMN node_id,
    DROP COLUMN overwrite,
    DROP COLUMN mime_type,
    DROP COLUMN created_by;
