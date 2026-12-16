-- name: GetNodeForUpdate :one
SELECT *
FROM nodes
WHERE id = $1 FOR UPDATE;

-- name: CreateChildNode :one
INSERT INTO nodes (id, owner_id, parent_id, name, kind, path)
SELECT @id::bigint,
       p.owner_id,
       p.id,
       @name::text,
       @kind::node_kind,
       p.path || @id::text
FROM nodes p
WHERE p.id = @parent_id::bigint
  AND p.kind <> 'file'
  AND p.deleted_at IS NULL
RETURNING *;

-- name: ListSubtree :many
SELECT *
  FROM nodes
  WHERE path <@ sqlc.arg(root_path)::ltree
  AND deleted_at IS NULL;

-- name: ListAncestors :many
SELECT a.*
FROM nodes a
         JOIN nodes n ON a.path @> n.path
WHERE n.id = $1
ORDER BY nlevel(a.path);

-- name: MoveSubtree :exec
UPDATE nodes
SET path = @new_parent_path::ltree || subpath(path, nlevel(@old_parent_path::ltree))
WHERE path <@ @old_path::ltree;

-- name: SetParent :exec
UPDATE nodes
SET parent_id = @parent_id::bigint,
    name = @name::text
WHERE id = @id::bigint;

-- name: UpdateSettings :one
UPDATE nodes
SET name = COALESCE(sqlc.narg(name), name),
    icon = COALESCE(sqlc.narg(icon), icon),
    color = COALESCE(sqlc.narg(color), color)
WHERE id = sqlc.arg(id)
RETURNING *;
