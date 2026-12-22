-- name: GetUserByID :one
SELECT *
FROM users
WHERE id = $1
LIMIT 1;

-- name: GetUserByKratosID :one
SELECT *
FROM users
WHERE kratos_id = $1
LIMIT 1;

-- name: CreateUser :exec
INSERT INTO users (id, kratos_id, name, email, system_admin)
VALUES ($1, $2, $3, $4, $5);

-- name: LockUserRegistration :exec
SELECT pg_advisory_xact_lock(732401923);

-- name: CountUsers :one
SELECT count(*)::bigint
FROM users;

-- name: EnsureUser :one
INSERT INTO users (id, kratos_id, email, name, system_admin)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT(kratos_id) DO UPDATE
SET email = EXCLUDED.email,
    name = EXCLUDED.name
RETURNING id;

-- name: PromoteFirstUserIfNoAdmin :execrows
UPDATE users
SET system_admin = TRUE
WHERE id = (SELECT id FROM users ORDER BY created_at ASC, id ASC LIMIT 1)
  AND NOT EXISTS (SELECT 1 FROM users WHERE system_admin);

-- name: UpdateUser :one
UPDATE users
SET name = COALESCE(sqlc.narg(name), name)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetAvatar :one
UPDATE users
SET avatar = $2
WHERE id = $1
RETURNING *;

-- name: RemoveAvatar :one
UPDATE users
SET avatar = NULL
WHERE id = $1
RETURNING *;
