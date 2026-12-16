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
INSERT INTO users (id, kratos_id, name, email)
VALUES ($1, $2, $3, $4);

-- name: EnsureUser :one
INSERT INTO users (id, kratos_id, email, name)
VALUES ($1, $2, $3, $4)
ON CONFLICT(kratos_id) DO UPDATE
SET email = EXCLUDED.email,
    name = EXCLUDED.name
RETURNING id;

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
