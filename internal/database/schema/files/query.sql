-- name: ListPolicyChain :many
SELECT p.*
    FROM nodes target
    JOIN nodes anc ON anc.path @> target.path
    JOIN folder_policies p ON p.node_id = anc.id
    WHERE target.id = @node_id::bigint
    ORDER BY nlevel(anc.path) DESC;

-- name: EnsureStorageUsage :exec
INSERT INTO storage_usage (owner_id, used_bytes, reserved_bytes)
    VALUES (@owner_id::bigint, 0, 0)
    ON CONFLICT (owner_id) DO NOTHING;

-- name: ReserveSpace :execrows
UPDATE storage_usage
    SET reserved_bytes = reserved_bytes + @size::bigint
    WHERE owner_id = @owner_id::bigint
    AND (quota_bytes IS NULL OR used_bytes + reserved_bytes + @size::bigint <= quota_bytes);

-- name: CommitSpace :exec
UPDATE storage_usage
    SET used_bytes = used_bytes + @actual::bigint,
    reserved_bytes = reserved_bytes - @reserved::bigint
    WHERE owner_id = @owner_id::bigint;

-- name: ReleaseSpace :exec
UPDATE storage_usage
    SET reserved_bytes = reserved_bytes - @reserved::bigint
    WHERE owner_id = @owner_id::bigint;

-- name: CreateUploadSession :one
INSERT INTO upload_sessions (id, owner_id, created_by, parent_id, name, mime_type, overwrite,
    s3_key, reserved_bytes, expires_at, index_for_search)
    VALUES (@id::bigint, @owner_id::bigint, @created_by::bigint, @parent_id::bigint, @name::text,
    @mime_type::text, @overwrite::boolean, @s3_key::text, @reserved_bytes::bigint,
    @expires_at::timestamptz, @index_for_search::boolean)
    RETURNING *;

-- name: GetUploadSession :one
SELECT * FROM upload_sessions WHERE id = @id::bigint;

-- name: GetUploadSessionForUpdate :one
SELECT * FROM upload_sessions WHERE id = @id::bigint FOR UPDATE;

-- name: CompleteUploadSession :exec
UPDATE upload_sessions
    SET status = 'completed', node_id = @node_id::bigint
    WHERE id = @id::bigint;

-- name: CloseUploadSession :exec
UPDATE upload_sessions
    SET status = @status::upload_status
    WHERE id = @id::bigint;

-- name: ListExpiredUploadSessions :many
SELECT id
    FROM upload_sessions
    WHERE status = 'active' AND expires_at < now()
    ORDER BY expires_at
    LIMIT @batch::int;

-- name: CreateBlob :one
INSERT INTO blobs (id, owner_id, s3_key, size_bytes, mime_type)
    VALUES (@id::bigint, @owner_id::bigint, @s3_key::text, @size_bytes::bigint, @mime_type::text)
    RETURNING *;

-- name: NextVersionNo :one
SELECT (COALESCE(MAX(version_no), 0) + 1)::int
    FROM file_versions
    WHERE node_id = @node_id::bigint;

-- name: CreateFileVersion :one
INSERT INTO file_versions (id, node_id, blob_id, ingest_profile_id, version_no, index_status, created_by)
    VALUES (@id::bigint, @node_id::bigint, @blob_id::bigint, sqlc.narg('ingest_profile_id')::bigint,
    @version_no::int, @index_status::index_status, @created_by::bigint)
    RETURNING *;

-- name: InsertOutbox :exec
INSERT INTO outbox (id, event_type, aggregate_id, payload)
    VALUES (@id::bigint, @event_type::text, @aggregate_id::bigint, @payload::jsonb);

-- name: GetNodeBlob :one
SELECT n.id, n.name, b.s3_key, b.mime_type, b.size_bytes
    FROM nodes n
    JOIN file_versions v ON v.id = n.current_version_id
    JOIN blobs b ON b.id = v.blob_id
    WHERE n.id = @id::bigint AND n.kind = 'file' AND n.deleted_at IS NULL;

-- name: GetFileIndexData :one
SELECT n.id, n.owner_id, n.path, n.name, n.size_bytes, n.mime_type, n.modified_at, b.s3_key,
    COALESCE((s.settings -> 'ai' ->> 'index_file_content')::boolean, false)::boolean AS index_content_enabled
    FROM nodes n
    JOIN file_versions v ON v.id = n.current_version_id
    JOIN blobs b ON b.id = v.blob_id
    LEFT JOIN user_settings s ON s.user_id = n.owner_id
    WHERE n.id = @id::bigint AND n.kind = 'file' AND n.deleted_at IS NULL;

-- name: GetOutboxEvent :one
SELECT * FROM outbox WHERE id = @id::bigint;

-- name: ListReadyOutboxEvents :many
SELECT * FROM outbox
    WHERE processed_at IS NULL
    AND available_at <= now()
    AND event_type = @event_type::text
    AND attempts < @max_attempts::int
    ORDER BY available_at, id
    LIMIT @batch_size::int;

-- name: MarkOutboxProcessed :exec
UPDATE outbox
    SET processed_at = now(), last_error = NULL
    WHERE id = @id::bigint AND processed_at IS NULL;

-- name: FailOutboxEvent :exec
UPDATE outbox
    SET attempts = attempts + 1,
    last_error = @last_error::text,
    available_at = now() + (LEAST(300, (attempts + 1) * 10) * interval '1 second')
    WHERE id = @id::bigint AND processed_at IS NULL;

-- name: RequeueUserFileIndexEvents :exec
INSERT INTO outbox (id, event_type, aggregate_id, payload)
SELECT -n.id, 'file_index', n.id, jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id)
    FROM nodes n
    WHERE n.owner_id = @owner_id::bigint
    AND n.kind = 'file'
    AND n.deleted_at IS NULL
    ON CONFLICT (id) DO UPDATE
    SET processed_at = NULL,
    attempts = 0,
    available_at = now(),
    last_error = NULL;

-- name: EnsureDefaultIngestProfile :one
INSERT INTO ingest_profiles (id, owner_id, name, config, revision)
VALUES (@owner_id::bigint, @owner_id::bigint, 'default', @config::jsonb, 1)
ON CONFLICT (owner_id, name) DO UPDATE
SET name = EXCLUDED.name
RETURNING *;

-- name: GetIngestProfile :one
SELECT * FROM ingest_profiles
WHERE id = @id::bigint;

-- name: EnsureRootIngestPolicy :exec
INSERT INTO folder_policies (node_id, mode, ingest_profile_id)
VALUES (@node_id::bigint, 'auto', @profile_id::bigint)
ON CONFLICT (node_id) DO UPDATE
SET mode = 'auto',
    ingest_profile_id = EXCLUDED.ingest_profile_id;

-- name: GetFileIngestData :one
SELECT n.id, n.owner_id, n.name, n.path, n.mime_type, n.size_bytes, n.modified_at,
    b.s3_key, b.size_bytes AS blob_size, v.id AS version_id, v.ingest_profile_id,
    v.index_status
    FROM nodes n
    JOIN file_versions v ON v.id = n.current_version_id
    JOIN blobs b ON b.id = v.blob_id
    WHERE n.id = @node_id::bigint
    AND n.kind = 'file'
    AND n.deleted_at IS NULL;

-- name: SetFileVersionIndexStatus :exec
UPDATE file_versions
SET index_status = @status::index_status
WHERE id = @id::bigint;

-- name: DeleteChunksForFile :exec
DELETE FROM chunks
WHERE version_id IN (
    SELECT id FROM file_versions WHERE node_id = @node_id::bigint
);

-- name: InsertChunk :one
INSERT INTO chunks (id, version_id, ordinal, page, start_offset, end_offset, hash, embedding_model, content)
VALUES (@id::bigint, @version_id::bigint, @ordinal::int, sqlc.narg('page')::int,
    @start_offset::int, @end_offset::int, @hash::text, @embedding_model::text, @content::text)
RETURNING *;

-- name: GetNodeIndexStatus :one
SELECT COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status
FROM nodes n
LEFT JOIN file_versions v ON v.id = n.current_version_id
WHERE n.id = @node_id::bigint;

-- name: MarkFileIndexPending :exec
UPDATE file_versions
SET index_status = 'pending'
WHERE id = (
    SELECT current_version_id FROM nodes
    WHERE id = @node_id::bigint AND kind = 'file' AND deleted_at IS NULL
);

-- name: MarkUserFilesIndexPending :exec
UPDATE file_versions v
SET index_status = 'pending'
FROM nodes n
WHERE v.id = n.current_version_id
AND n.owner_id = @owner_id::bigint
AND n.kind = 'file'
AND n.deleted_at IS NULL;

-- name: UpsertFileIngestEvent :one
INSERT INTO outbox (id, event_type, aggregate_id, payload)
SELECT -(n.id * 2), 'file_ingest', n.id, jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id)
FROM nodes n
WHERE n.id = @node_id::bigint
AND n.kind = 'file'
AND n.deleted_at IS NULL
ON CONFLICT (id) DO UPDATE
SET processed_at = NULL,
attempts = 0,
available_at = now(),
last_error = NULL
RETURNING id;

-- name: GetFileChunks :many
SELECT c.id, c.ordinal, c.page, c.content
FROM chunks c
JOIN file_versions v ON v.id = c.version_id
JOIN nodes n ON n.current_version_id = v.id
WHERE n.id = @node_id::bigint
  AND n.kind = 'file'
  AND n.deleted_at IS NULL
ORDER BY c.ordinal
LIMIT @max_chunks::int;

-- name: DeleteOldFileVersions :many
WITH old AS (
    DELETE FROM file_versions
    WHERE node_id = @node_id::bigint
      AND id <> @keep_version_id::bigint
    RETURNING blob_id
)
SELECT b.id, b.owner_id, b.s3_key, b.size_bytes
FROM old
JOIN blobs b ON b.id = old.blob_id
WHERE NOT EXISTS (
    SELECT 1 FROM file_versions v2 WHERE v2.blob_id = b.id
);

-- name: DeleteBlobsByIDs :exec
DELETE FROM blobs
WHERE id = ANY(@ids::bigint[]);

-- name: DecrementStorageUsageByOwner :exec
UPDATE storage_usage
SET used_bytes = GREATEST(0, used_bytes - @amount::bigint)
WHERE owner_id = @owner_id::bigint;

-- name: GetChunksByIDs :many
SELECT c.id, c.version_id, c.ordinal, c.page, c.content
FROM chunks c
WHERE c.id = ANY(@ids::bigint[]);
