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
    s3_key, reserved_bytes, expires_at)
    VALUES (@id::bigint, @owner_id::bigint, @created_by::bigint, @parent_id::bigint, @name::text,
    @mime_type::text, @overwrite::boolean, @s3_key::text, @reserved_bytes::bigint,
    @expires_at::timestamptz)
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
