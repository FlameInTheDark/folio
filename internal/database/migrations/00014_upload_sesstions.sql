-- +goose Up
ALTER TABLE upload_sessions
    ADD COLUMN created_by BIGINT REFERENCES users(id),
    ADD COLUMN mime_type  TEXT NOT NULL DEFAULT 'application/octet-stream',
    ADD COLUMN overwrite  BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN node_id    BIGINT REFERENCES nodes(id),
    ALTER COLUMN s3_upload_id DROP NOT NULL;

UPDATE upload_sessions SET created_by = owner_id;
ALTER TABLE upload_sessions ALTER COLUMN created_by SET NOT NULL;

ALTER TABLE blobs ALTER COLUMN sha256 DROP NOT NULL;

-- +goose Down
UPDATE blobs SET sha256 = '' WHERE sha256 IS NULL;
ALTER TABLE blobs ALTER COLUMN sha256 SET NOT NULL;

UPDATE upload_sessions SET s3_upload_id = '' WHERE s3_upload_id IS NULL;
ALTER TABLE upload_sessions
    ALTER COLUMN s3_upload_id SET NOT NULL,
    DROP COLUMN node_id,
    DROP COLUMN overwrite,
    DROP COLUMN mime_type,
    DROP COLUMN created_by;
