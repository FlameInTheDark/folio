-- name: CreateUserStorageUsage :one
INSERT INTO storage_usage (owner_id, used_bytes, reserved_bytes)
VALUES ($1, 0, 0)
RETURNING *;

-- name: UpdateUsage :one
UPDATE storage_usage
SET used_bytes = $2
WHERE owner_id = $1
RETURNING *;

-- name: Reserve :one
UPDATE storage_usage
SET reserved_bytes = reserved_bytes + $2
WHERE owner_id = $1
RETURNING *;

-- name: ReleaseReserved :one
UPDATE storage_usage
SET reserved_bytes = GREATEST(reserved_bytes - $2, 0)
WHERE owner_id = $1
RETURNING *;

-- name: GetUserStorageUsage :one
SELECT *
FROM storage_usage
WHERE owner_id = $1;

-- name: SetUserQuota :one
UPDATE storage_usage
SET quota_bytes = $2
WHERE owner_id = $1
RETURNING *;
