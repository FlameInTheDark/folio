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
    s3_key, reserved_bytes, expires_at, index_for_search, generate_description)
    VALUES (@id::bigint, @owner_id::bigint, @created_by::bigint, @parent_id::bigint, @name::text,
    @mime_type::text, @overwrite::boolean, @s3_key::text, @reserved_bytes::bigint,
    @expires_at::timestamptz, @index_for_search::boolean, sqlc.narg('generate_description')::boolean)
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
INSERT INTO file_versions (id, node_id, blob_id, ingest_profile_id, version_no, index_status, created_by, generate_description)
    VALUES (@id::bigint, @node_id::bigint, @blob_id::bigint, sqlc.narg('ingest_profile_id')::bigint,
    @version_no::int, @index_status::index_status, @created_by::bigint, sqlc.narg('generate_description')::boolean)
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
    COALESCE((s.settings -> 'ai' ->> 'index_file_content')::boolean, false)::boolean AS index_content_enabled,
    COALESCE(fd.user_description, '') AS user_description,
    CASE WHEN fd.ai_version_id = n.current_version_id AND NOT COALESCE(fd.ai_dismissed, false)
         THEN COALESCE(fd.ai_description, '') ELSE '' END AS ai_description,
    COALESCE((SELECT NOT COALESCE((ins.settings -> 'ai' ->> 'descriptions_disabled')::boolean, false)
              FROM instance_settings ins WHERE ins.id = 1), true)::boolean AS descriptions_enabled
    FROM nodes n
    JOIN file_versions v ON v.id = n.current_version_id
    JOIN blobs b ON b.id = v.blob_id
    LEFT JOIN user_settings s ON s.user_id = n.owner_id
    LEFT JOIN file_descriptions fd ON fd.node_id = n.id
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
    v.index_status, v.generate_description,
    COALESCE((us.settings -> 'ai' ->> 'generate_descriptions')::boolean, false)::boolean AS user_generate_descriptions,
    COALESCE((SELECT (ins.settings -> 'ai' ->> 'descriptions_disabled')::boolean FROM instance_settings ins WHERE ins.id = 1), false)::boolean AS descriptions_disabled
    FROM nodes n
    JOIN file_versions v ON v.id = n.current_version_id
    JOIN blobs b ON b.id = v.blob_id
    LEFT JOIN user_settings us ON us.user_id = n.owner_id
    WHERE n.id = @node_id::bigint
    AND n.kind = 'file'
    AND n.deleted_at IS NULL;

-- name: SetFileVersionIndexStatus :exec
UPDATE file_versions
SET index_status = @status::index_status
WHERE id = @id::bigint;

-- name: MarkFileVersionIndexed :exec
WITH updated AS (
    UPDATE file_versions
    SET index_status = 'indexed'
    WHERE id = @id::bigint
    RETURNING node_id
)
UPDATE nodes
SET indexed_at = now()
WHERE id IN (SELECT node_id FROM updated)
  AND current_version_id = @id::bigint;

-- name: CarryNodeIndexedAt :exec
UPDATE nodes n
SET indexed_at = v.created_at
FROM file_versions v
WHERE n.id = @node_id::bigint
  AND v.id = n.current_version_id
  AND v.index_status = 'indexed'
  AND n.indexed_at IS NULL;

-- name: MarkFileVersionSkipped :exec
WITH updated AS (
    UPDATE file_versions
    SET index_status = 'skipped'
    WHERE id = @id::bigint
    RETURNING node_id
)
UPDATE nodes
SET indexed_at = NULL
WHERE id IN (SELECT node_id FROM updated)
  AND current_version_id = @id::bigint;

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

-- name: GetNodeIndexInfo :one
SELECT COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status,
    n.indexed_at
FROM nodes n
LEFT JOIN file_versions v ON v.id = n.current_version_id
WHERE n.id = @node_id::bigint;

-- name: GetUserReingestOnUpdate :one
SELECT COALESCE(
    (SELECT (settings -> 'ai' ->> 'reingest_on_update')::boolean
     FROM user_settings
     WHERE user_id = @user_id::bigint),
    false
)::boolean AS enabled;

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
SELECT -(n.id * 2), 'file_ingest', n.id, jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id, 'version_id', n.current_version_id)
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

-- name: GetFileDescription :one
SELECT * FROM file_descriptions WHERE node_id = @node_id::bigint;

-- name: UpsertUserDescription :exec
INSERT INTO file_descriptions (node_id, user_description, user_description_updated_by, user_description_updated_at, updated_at)
VALUES (@node_id::bigint, @text::text, @user_id::bigint, now(), now())
ON CONFLICT (node_id) DO UPDATE
SET user_description = EXCLUDED.user_description,
    user_description_updated_by = EXCLUDED.user_description_updated_by,
    user_description_updated_at = now(),
    updated_at = now();

-- name: SetAIDescription :exec
INSERT INTO file_descriptions (node_id, ai_description, ai_status, ai_error, ai_model, ai_version_id,
    ai_generated_at, ai_edited, ai_dismissed, updated_at)
VALUES (@node_id::bigint, @text::text, @status::text, @error::text, @model::text, @version_id::bigint,
    now(), false, false, now())
ON CONFLICT (node_id) DO UPDATE
SET ai_description = EXCLUDED.ai_description,
    ai_status = EXCLUDED.ai_status,
    ai_error = EXCLUDED.ai_error,
    ai_model = EXCLUDED.ai_model,
    ai_version_id = EXCLUDED.ai_version_id,
    ai_generated_at = now(),
    ai_edited = false,
    ai_dismissed = false,
    updated_at = now();

-- name: SetAIDescriptionStatus :exec
INSERT INTO file_descriptions (node_id, ai_status, ai_error, ai_model, ai_version_id, updated_at)
VALUES (@node_id::bigint, @status::text, @error::text, @model::text,
        (SELECT current_version_id FROM nodes WHERE id = @node_id::bigint), now())
ON CONFLICT (node_id) DO UPDATE
SET ai_status = EXCLUDED.ai_status,
    ai_error = EXCLUDED.ai_error,
    ai_model = EXCLUDED.ai_model,
    ai_version_id = EXCLUDED.ai_version_id,
    updated_at = now();

-- name: EditAIDescription :exec
INSERT INTO file_descriptions (node_id, ai_description, ai_status, ai_error, ai_version_id, ai_generated_at, ai_edited, ai_dismissed, updated_at)
VALUES (@node_id::bigint, @text::text, 'ready', '', @version_id::bigint, now(), true, false, now())
ON CONFLICT (node_id) DO UPDATE
SET ai_description = EXCLUDED.ai_description,
    ai_status = 'ready',
    ai_error = '',
    ai_version_id = EXCLUDED.ai_version_id,
    ai_generated_at = now(),
    ai_edited = true,
    ai_dismissed = false,
    updated_at = now();

-- name: DeleteAIDescription :exec
INSERT INTO file_descriptions (node_id, ai_description, ai_status, ai_error, ai_edited, ai_dismissed, updated_at)
VALUES (@node_id::bigint, '', 'none', '', false, true, now())
ON CONFLICT (node_id) DO UPDATE
SET ai_description = '',
    ai_status = 'none',
    ai_error = '',
    ai_edited = false,
    ai_dismissed = true,
    updated_at = now();

-- name: ClearAIDescriptionForRegenerate :exec
INSERT INTO file_descriptions (node_id, ai_description, ai_status, ai_error, ai_version_id, ai_edited, ai_dismissed, updated_at)
VALUES (@node_id::bigint, '', 'pending', '',
        (SELECT current_version_id FROM nodes WHERE id = @node_id::bigint), false, false, now())
ON CONFLICT (node_id) DO UPDATE
SET ai_description = '',
    ai_status = 'pending',
    ai_error = '',
    ai_version_id = EXCLUDED.ai_version_id,
    ai_edited = false,
    ai_dismissed = false,
    updated_at = now();

-- name: ForceVersionDescription :exec
UPDATE file_versions
SET generate_description = TRUE, index_status = 'pending'
WHERE id = (SELECT current_version_id FROM nodes WHERE id = @node_id::bigint AND kind = 'file' AND deleted_at IS NULL);

-- name: ResetSubtreeDescriptionOverrides :exec
UPDATE file_versions v
SET generate_description = NULL
FROM nodes n
WHERE v.id = n.current_version_id
  AND n.kind = 'file'
  AND n.deleted_at IS NULL
  AND n.path <@ @root_path::ltree;

-- name: GetFolderPolicyRow :one
SELECT * FROM folder_policies WHERE node_id = @node_id::bigint;

-- name: UpsertFolderPolicy :exec
INSERT INTO folder_policies (node_id, mode, generate_descriptions, reingest_on_update)
VALUES (@node_id::bigint, @mode::ingest_mode, sqlc.narg('generate_descriptions')::boolean,
    sqlc.narg('reingest_on_update')::boolean)
ON CONFLICT (node_id) DO UPDATE
SET mode = EXCLUDED.mode,
    generate_descriptions = EXCLUDED.generate_descriptions,
    reingest_on_update = EXCLUDED.reingest_on_update;

-- name: UpsertFileIndexEvent :one
INSERT INTO outbox (id, event_type, aggregate_id, payload)
SELECT -(n.id * 3), 'file_index', n.id, jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id, 'version_id', n.current_version_id)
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

-- name: NodeHasActiveLock :one
SELECT EXISTS(
    SELECT 1
    FROM node_locks l
    JOIN nodes locked_node ON locked_node.id = l.node_id
    JOIN nodes target ON target.id = @node_id::bigint
    WHERE l.expires_at > now()
      AND l.owner_id = target.owner_id
      AND (
          l.node_id = target.id
          OR (l.recursive AND locked_node.path @> target.path)
      )
) AS locked;

-- name: SubtreeHasActiveLock :one
SELECT EXISTS(
    SELECT 1
    FROM node_locks l
    JOIN nodes locked_node ON locked_node.id = l.node_id
    JOIN nodes target ON target.id = @node_id::bigint
    WHERE l.expires_at > now()
      AND l.owner_id = target.owner_id
      AND (
          locked_node.id = target.id
          OR locked_node.path <@ target.path
          OR (l.recursive AND locked_node.path @> target.path)
      )
) AS locked;

-- name: AdjustStorageUsage :execrows
UPDATE storage_usage
SET used_bytes = used_bytes + @delta::bigint
WHERE owner_id = @owner_id::bigint
  AND used_bytes + @delta::bigint >= 0
  AND (quota_bytes IS NULL OR used_bytes + @delta::bigint <= quota_bytes);

-- name: GetFileMetadataSource :one
SELECT n.id AS node_id, n.owner_id, v.id AS version_id, n.name, b.s3_key, b.mime_type, b.size_bytes,
    COALESCE(b.sha256, '')::text AS sha256
FROM nodes n
JOIN file_versions v ON v.id = n.current_version_id
JOIN blobs b ON b.id = v.blob_id
WHERE n.id = @node_id::bigint AND n.kind = 'file' AND n.deleted_at IS NULL;

-- name: GetNodeFileMetadata :one
SELECT n.id AS node_id, n.owner_id, n.name, v.id AS current_version_id, b.size_bytes, b.mime_type,
    COALESCE(b.sha256, '')::text AS sha256,
    n.modified_at, v.created_at AS version_created_at, v.version_no,
    COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status,
    COALESCE(m.version_id, 0)::bigint AS metadata_version_id,
    COALESCE(m.status, 'none')::text AS metadata_status,
    COALESCE(m.metadata, '{}'::jsonb) AS metadata,
    COALESCE(m.error, '')::text AS metadata_error,
    m.extracted_at, m.updated_at AS metadata_updated_at,
    COALESCE(m.extractor_version, 0)::int AS extractor_version
FROM nodes n
JOIN file_versions v ON v.id = n.current_version_id
JOIN blobs b ON b.id = v.blob_id
LEFT JOIN file_metadata m ON m.node_id = n.id
WHERE n.id = @node_id::bigint AND n.kind = 'file' AND n.deleted_at IS NULL;

-- name: SetBlobSHA256 :exec
UPDATE blobs
SET sha256 = @sha256::text
WHERE s3_key = @s3_key::text AND (sha256 IS NULL OR sha256 = '');

-- name: GetFileMetadataRowForUpdate :one
SELECT * FROM file_metadata WHERE node_id = @node_id::bigint FOR UPDATE;

-- name: UpsertFileMetadataPending :exec
INSERT INTO file_metadata (node_id, version_id, status, metadata, error, extracted_at, updated_at)
VALUES (@node_id::bigint, @version_id::bigint, 'pending', '{}'::jsonb, '', NULL, now())
ON CONFLICT (node_id) DO UPDATE
SET version_id = EXCLUDED.version_id,
    status = 'pending',
    metadata = '{}'::jsonb,
    error = '',
    extracted_at = NULL,
    updated_at = now();

-- name: UpsertFileMetadataRefreshPending :exec
INSERT INTO file_metadata (node_id, version_id, status, metadata, error, extracted_at, updated_at)
VALUES (@node_id::bigint, @version_id::bigint, 'pending', '{}'::jsonb, '', NULL, now())
ON CONFLICT (node_id) DO UPDATE
SET version_id = EXCLUDED.version_id,
    status = 'pending',
    metadata = CASE WHEN file_metadata.version_id = EXCLUDED.version_id THEN file_metadata.metadata ELSE '{}'::jsonb END,
    error = '',
    extracted_at = CASE WHEN file_metadata.version_id = EXCLUDED.version_id THEN file_metadata.extracted_at ELSE NULL END,
    updated_at = now();

-- name: MarkFileMetadataProcessing :execrows
UPDATE file_metadata
SET status = 'processing', error = '', updated_at = now()
WHERE node_id = @node_id::bigint AND version_id = @version_id::bigint;

-- name: SaveFileMetadata :execrows
UPDATE file_metadata m
SET status = @status::text,
    metadata = @metadata::jsonb,
    error = @error::text,
    extractor_version = @extractor_version::int,
    extracted_at = CASE WHEN @status::text = 'ready' THEN now() ELSE m.extracted_at END,
    updated_at = now()
WHERE m.node_id = @node_id::bigint
  AND m.version_id = @version_id::bigint
  AND EXISTS (
      SELECT 1 FROM nodes n
      WHERE n.id = m.node_id AND n.current_version_id = m.version_id AND n.deleted_at IS NULL
  );

-- name: SaveFileMetadataFailure :execrows
UPDATE file_metadata m
SET status = @status::text,
    error = @error::text,
    updated_at = now()
WHERE m.node_id = @node_id::bigint
  AND m.version_id = @version_id::bigint
  AND EXISTS (
      SELECT 1 FROM nodes n
      WHERE n.id = m.node_id AND n.current_version_id = m.version_id AND n.deleted_at IS NULL
  );
