-- name: GetInstanceSettings :one
SELECT *
FROM instance_settings
WHERE id = 1;

-- name: UpsertInstanceSettings :one
INSERT INTO instance_settings (id, settings, version, updated_by, updated_at)
VALUES (1, @settings::jsonb, 1, @updated_by::bigint, now())
ON CONFLICT (id) DO UPDATE
SET settings = EXCLUDED.settings,
    version = instance_settings.version + 1,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
RETURNING *;

-- name: InsertAuditLog :exec
INSERT INTO admin_audit_log (id, actor_id, action, target_type, target_id, metadata)
VALUES (@id::bigint, @actor_id::bigint, @action::text, @target_type::text, @target_id::text, @metadata::jsonb);

-- name: ListAuditLog :many
SELECT l.id, l.actor_id, COALESCE(u.name, '') AS actor_name, COALESCE(u.email, '') AS actor_email,
    l.action, l.target_type, l.target_id, l.metadata, l.created_at
FROM admin_audit_log l
LEFT JOIN users u ON u.id = l.actor_id
ORDER BY l.created_at DESC, l.id DESC
LIMIT @page_size::int OFFSET @page_offset::int;

-- name: DeleteAuditLogBefore :execrows
DELETE FROM admin_audit_log
WHERE created_at < @before::timestamptz;

-- name: CreateInvitation :one
INSERT INTO invitations (id, email, token_hash, system_admin, created_by, expires_at)
VALUES (@id::bigint, @email::text, @token_hash::text, @system_admin::boolean, @created_by::bigint, @expires_at::timestamptz)
RETURNING *;

-- name: ListInvitations :many
SELECT i.id, i.email, i.system_admin, i.created_by, COALESCE(u.name, '') AS creator_name,
    i.expires_at, i.accepted_at, i.accepted_by, i.revoked_at, i.created_at
FROM invitations i
LEFT JOIN users u ON u.id = i.created_by
ORDER BY i.created_at DESC, i.id DESC
LIMIT @page_size::int;

-- name: GetInvitationByID :one
SELECT i.id, i.email, i.token_hash, i.system_admin, i.created_by, COALESCE(u.name, '') AS creator_name,
    i.expires_at, i.accepted_at, i.accepted_by, i.revoked_at, i.created_at
FROM invitations i
LEFT JOIN users u ON u.id = i.created_by
WHERE i.id = @id::bigint
LIMIT 1;

-- name: GetInvitationByTokenHash :one
SELECT *
FROM invitations
WHERE token_hash = @token_hash::text
LIMIT 1;

-- name: ListInvitationViews :many
SELECT i.id, i.email, i.token_hash, i.system_admin, i.created_by, COALESCE(u.name, '') AS creator_name,
    i.expires_at, i.accepted_at, i.accepted_by, i.revoked_at, i.created_at
FROM invitations i
LEFT JOIN users u ON u.id = i.created_by
ORDER BY i.created_at DESC, i.id DESC
LIMIT @page_size::int OFFSET @page_offset::int;

-- name: LockAdminMembers :exec
SELECT pg_advisory_xact_lock(732401924);

-- name: ConsumeInvitation :one
UPDATE invitations
SET accepted_at = now(),
    accepted_by = @accepted_by::bigint
WHERE id = @id::bigint
  AND accepted_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > now()
RETURNING *;

-- name: RevokeInvitation :execrows
UPDATE invitations
SET revoked_at = now()
WHERE id = @id::bigint
  AND accepted_at IS NULL
  AND revoked_at IS NULL;

-- name: RevokePendingInvitationByEmail :exec
UPDATE invitations
SET revoked_at = now()
WHERE email = @email::text
  AND accepted_at IS NULL
  AND revoked_at IS NULL;

-- name: RotateInvitation :one
UPDATE invitations
SET token_hash = @token_hash::text,
    expires_at = @expires_at::timestamptz
WHERE id = @id::bigint
  AND accepted_at IS NULL
  AND revoked_at IS NULL
RETURNING *;

-- name: ListMembers :many
SELECT u.id, u.name, u.email, u.system_admin, u.disabled_at, u.created_at,
    COALESCE(su.used_bytes, 0)::bigint AS used_bytes,
    COALESCE(su.reserved_bytes, 0)::bigint AS reserved_bytes,
    su.quota_bytes
FROM users u
LEFT JOIN storage_usage su ON su.owner_id = u.id
ORDER BY u.created_at ASC, u.id ASC;

-- name: GetMember :one
SELECT u.id, u.name, u.email, u.system_admin, u.disabled_at, u.created_at,
    COALESCE(su.used_bytes, 0)::bigint AS used_bytes,
    COALESCE(su.reserved_bytes, 0)::bigint AS reserved_bytes,
    su.quota_bytes
FROM users u
LEFT JOIN storage_usage su ON su.owner_id = u.id
WHERE u.id = @id::bigint
LIMIT 1;

-- name: CountActiveSystemAdmins :one
SELECT count(*)::bigint
FROM users
WHERE system_admin = TRUE AND disabled_at IS NULL;

-- name: SetUserSystemAdmin :one
UPDATE users
SET system_admin = @system_admin::boolean
WHERE id = @id::bigint
RETURNING id, kratos_id, name, email, created_at, avatar, system_admin, disabled_at;

-- name: SetUserDisabledAt :one
UPDATE users
SET disabled_at = CASE WHEN @disabled::boolean THEN now() ELSE NULL END
WHERE id = @id::bigint
RETURNING id, kratos_id, name, email, created_at, avatar, system_admin, disabled_at;

-- name: UpdateAllStorageQuotas :execrows
UPDATE storage_usage
SET quota_bytes = @quota_bytes::bigint;

-- name: CountFileIndexStatuses :one
SELECT
    count(*)::bigint AS total,
    count(*) FILTER (WHERE v.index_status = 'pending')::bigint AS pending,
    count(*) FILTER (WHERE v.index_status = 'processing')::bigint AS processing,
    count(*) FILTER (WHERE v.index_status = 'indexed')::bigint AS indexed,
    count(*) FILTER (WHERE v.index_status = 'failed')::bigint AS failed,
    count(*) FILTER (WHERE v.index_status = 'skipped')::bigint AS skipped
FROM nodes n
JOIN file_versions v ON v.id = n.current_version_id
WHERE n.kind = 'file' AND n.deleted_at IS NULL;

-- name: ListRootNodes :many
SELECT id, owner_id, path
FROM nodes
WHERE kind = 'root'
ORDER BY owner_id;

-- name: CountAuditLog :one
SELECT count(*)::bigint
FROM admin_audit_log;

-- name: ListAIProviders :many
SELECT *
FROM ai_providers
ORDER BY created_at ASC, id ASC;

-- name: GetAIProvider :one
SELECT *
FROM ai_providers
WHERE id = @id::bigint
LIMIT 1;

-- name: CreateAIProvider :one
INSERT INTO ai_providers (id, kind, name, base_url, api_key_ciphertext, api_key_last4, enabled, options)
VALUES (@id::bigint, @kind::text, @name::text, @base_url::text,
        sqlc.narg('api_key_ciphertext')::text, @api_key_last4::text,
        @enabled::boolean, @options::jsonb)
RETURNING *;

-- name: UpdateAIProvider :one
UPDATE ai_providers
SET name = @name::text,
    base_url = @base_url::text,
    enabled = @enabled::boolean,
    options = @options::jsonb,
    api_key_ciphertext = COALESCE(sqlc.narg('api_key_ciphertext')::text, api_key_ciphertext),
    api_key_last4 = COALESCE(sqlc.narg('api_key_last4')::text, api_key_last4),
    updated_at = now()
WHERE id = @id::bigint
RETURNING *;

-- name: DeleteAIProvider :execrows
DELETE FROM ai_providers
WHERE id = @id::bigint;

-- name: UpdateDefaultIngestProfiles :execrows
UPDATE ingest_profiles
SET config = @config::jsonb,
    revision = revision + 1
WHERE name = 'default';

-- name: MarkAllFilesIndexPending :exec
UPDATE file_versions v
SET index_status = 'pending'
FROM nodes n
WHERE v.id = n.current_version_id
  AND n.kind = 'file'
  AND n.deleted_at IS NULL;

-- name: UpsertAllFileIngestEvents :many
INSERT INTO outbox (id, event_type, aggregate_id, payload)
SELECT -n.id, 'file_ingest', n.id,
       jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id, 'profile_id', v.ingest_profile_id)
FROM nodes n
JOIN file_versions v ON v.id = n.current_version_id
WHERE n.kind = 'file'
  AND n.deleted_at IS NULL
ON CONFLICT (id) DO UPDATE
SET processed_at = NULL,
    attempts = 0,
    available_at = now(),
    last_error = NULL
RETURNING id;

-- name: UpsertAllFileIndexEvents :many
INSERT INTO outbox (id, event_type, aggregate_id, payload)
SELECT -n.id, 'file_index', n.id, jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id)
FROM nodes n
WHERE n.kind = 'file'
  AND n.deleted_at IS NULL
ON CONFLICT (id) DO UPDATE
SET processed_at = NULL,
    attempts = 0,
    available_at = now(),
    last_error = NULL
RETURNING id;

-- name: ClearFileChunks :exec
DELETE FROM chunks;

-- name: UpdateStorageQuotaForAll :execrows
UPDATE storage_usage
SET quota_bytes = @quota_bytes::bigint;

-- name: GetUserByEmail :one
SELECT *
FROM users
WHERE lower(email) = lower(@email::text)
LIMIT 1;

-- name: CountPendingInvitations :one
SELECT count(*)::bigint
FROM invitations
WHERE accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now();
