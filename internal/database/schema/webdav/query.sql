-- name: ListWebDAVCredentials :many
SELECT id, label, read_only, created_at, last_used_at
FROM webdav_credentials
WHERE user_id = @user_id::bigint
ORDER BY created_at DESC, id DESC;

-- name: CreateWebDAVCredential :one
INSERT INTO webdav_credentials (id, user_id, label, password_hash, read_only, created_at)
VALUES (@id::bigint, @user_id::bigint, @label::text, @password_hash::text, @read_only::boolean, now())
RETURNING id, label, read_only, created_at, last_used_at;

-- name: DeleteWebDAVCredential :execrows
DELETE FROM webdav_credentials
WHERE id = @id::bigint
  AND user_id = @user_id::bigint;

-- name: AuthenticateWebDAVCredential :one
SELECT c.id, c.user_id, c.read_only, u.email, u.name, u.disabled_at
FROM webdav_credentials c
JOIN users u ON u.id = c.user_id
WHERE c.password_hash = @password_hash::text
  AND lower(u.email) = lower(@email::text);

-- name: TouchWebDAVCredentialLastUsed :exec
UPDATE webdav_credentials
SET last_used_at = now()
WHERE id = @id::bigint
  AND (last_used_at IS NULL OR last_used_at < now() - interval '5 minutes');
