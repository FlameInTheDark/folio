-- name: CreateRootNode :one
INSERT INTO nodes (id, owner_id, parent_id, name, kind, path)
  VALUES (@id::bigint, @owner_id::bigint, NULL, @name::text, 'root', (@id::bigint)::text::ltree)
  RETURNING *;

-- name: CreateFolder :one
INSERT INTO nodes (id, owner_id, parent_id, name, kind, path, icon, color)
  SELECT @id::bigint, p.owner_id, p.id, @name::text, 'folder'::node_kind,
  p.path || (@id::bigint)::text,
  sqlc.narg('icon')::text, sqlc.narg('color')::text
  FROM nodes p
  WHERE p.id = @parent_id::bigint AND p.kind <> 'file' AND p.deleted_at IS NULL
  RETURNING *;

-- name: CreateFileNode :one
INSERT INTO nodes (id, owner_id, parent_id, name, kind, path,
  current_version_id, size_bytes, mime_type)
  SELECT @id::bigint, p.owner_id, p.id, @name::text, 'file'::node_kind,
  p.path || (@id::bigint)::text,
  @version_id::bigint, @size_bytes::bigint, @mime_type::text
  FROM nodes p
  WHERE p.id = @parent_id::bigint AND p.kind <> 'file' AND p.deleted_at IS NULL
  RETURNING *;

-- name: GetNode :one
SELECT * FROM nodes WHERE id = @id::bigint;

-- name: GetNodeForUpdate :one
SELECT * FROM nodes WHERE id = @id::bigint FOR UPDATE;

-- name: GetRootNode :one
SELECT * FROM nodes WHERE owner_id = @owner_id::bigint AND kind = 'root';

-- name: GetChildByName :one
SELECT * FROM nodes
  WHERE parent_id = @parent_id::bigint
  AND name = @name::text
  AND deleted_at IS NULL;

-- name: GetNodesByIDs :many
SELECT id, owner_id, parent_id, kind, name, path,
  size_bytes, mime_type, modified_at, has_acl, icon, color
  FROM nodes
  WHERE id = ANY(@ids::bigint[]) AND deleted_at IS NULL;

-- name: ListNodeNames :many
SELECT id, name FROM nodes WHERE id = ANY(@ids::bigint[]);

-- name: ListAncestors :many
SELECT a.id, a.name, a.kind, a.path
  FROM nodes a
  JOIN nodes n ON a.path @> n.path
  WHERE n.id = @id::bigint
  ORDER BY nlevel(a.path);

-- name: ListFolders :many
SELECT id, parent_id, kind, name, path, icon, color
  FROM nodes
  WHERE owner_id = @owner_id::bigint
  AND kind IN ('root', 'folder')
  AND deleted_at IS NULL
  ORDER BY path;

-- name: ListChildren :many
SELECT id, kind, name, size_bytes, mime_type, modified_at, has_acl, icon, color
  FROM nodes
  WHERE parent_id = @parent_id::bigint
  AND deleted_at IS NULL
  AND (kind, name, id) > (@after_kind::node_kind, @after_name::text, @after_id::bigint)
  ORDER BY kind, name, id
  LIMIT @page_size::int;

-- name: ListChildrenByModified :many
SELECT id, kind, name, size_bytes, mime_type, modified_at, has_acl, icon, color
  FROM nodes
  WHERE parent_id = @parent_id::bigint
  AND deleted_at IS NULL
  AND (modified_at, id) < (@after_modified::timestamptz, @after_id::bigint)
  ORDER BY modified_at DESC, id DESC
  LIMIT @page_size::int;

-- name: ListSubtreeFiles :many
SELECT id, current_version_id, path, mime_type, size_bytes
  FROM nodes
  WHERE path <@ @root_path::ltree
  AND kind = 'file'
  AND deleted_at IS NULL
  AND id > @after_id::bigint
  ORDER BY id
  LIMIT @batch::int;

-- name: SumFolderUsage :one
SELECT COALESCE(SUM(size_bytes), 0)::bigint AS total_bytes,
  COUNT(*)::bigint                     AS file_count
  FROM nodes
  WHERE path <@ @root_path::ltree
  AND kind = 'file'
  AND deleted_at IS NULL;

-- name: RenameNode :one
UPDATE nodes SET name = @name::text
  WHERE id = @id::bigint AND kind <> 'root'
  RETURNING *;

-- name: SetNodeAppearance :one
UPDATE nodes
  SET icon  = sqlc.narg('icon')::text,
  color = sqlc.narg('color')::text
  WHERE id = @id::bigint
  RETURNING *;

-- name: SetCurrentVersion :exec
UPDATE nodes n
  SET current_version_id = v.id,
  size_bytes  = b.size_bytes,
  mime_type   = b.mime_type,
  modified_at = v.created_at
  FROM file_versions v
  JOIN blobs b ON b.id = v.blob_id
  WHERE n.id = @node_id::bigint AND v.id = @version_id::bigint;

-- name: RefreshHasACL :exec
UPDATE nodes
  SET has_acl = EXISTS (SELECT 1 FROM permissions WHERE node_id = @id::bigint)
  WHERE id = @id::bigint;

-- name: SetParent :exec
UPDATE nodes
  SET parent_id = @parent_id::bigint,
  name = COALESCE(sqlc.narg('name')::text, name)
  WHERE id = @id::bigint AND kind <> 'root';

-- name: MoveSubtree :exec
UPDATE nodes
  SET path = @new_parent_path::ltree || subpath(path, nlevel(@old_parent_path::ltree))
  WHERE path <@ @old_path::ltree;

-- name: SoftDeleteSubtree :exec
UPDATE nodes
  SET deleted_at  = @deleted_at::timestamptz,
  purge_after = @purge_after::timestamptz
  WHERE path <@ @path::ltree
  AND deleted_at IS NULL
  AND kind <> 'root';

-- name: RestoreSubtree :exec
UPDATE nodes
  SET deleted_at = NULL, purge_after = NULL
  WHERE path <@ @path::ltree
  AND deleted_at = @deleted_at::timestamptz;

-- name: ListTrash :many
SELECT n.id, n.kind, n.name, n.size_bytes, n.mime_type, n.deleted_at, n.purge_after
  FROM nodes n
  JOIN nodes p ON p.id = n.parent_id
  WHERE n.owner_id = @owner_id::bigint
  AND n.deleted_at IS NOT NULL
  AND (p.deleted_at IS NULL OR p.deleted_at <> n.deleted_at)
  AND (n.deleted_at, n.id) < (@after_deleted::timestamptz, @after_id::bigint)
  ORDER BY n.deleted_at DESC, n.id DESC
  LIMIT @page_size::int;

-- name: ListExpiredNodeIDs :many
SELECT n.id
  FROM nodes n
  WHERE n.deleted_at IS NOT NULL
  AND n.purge_after <= now()
  AND NOT EXISTS (
  SELECT 1 FROM nodes d
  WHERE d.path <@ n.path AND d.id <> n.id
  AND (d.deleted_at IS NULL OR d.purge_after IS NULL OR d.purge_after > now())
  )
  ORDER BY nlevel(n.path) DESC, n.id
  LIMIT @batch::int;

-- name: DeleteNodesByIDs :exec
DELETE FROM nodes
  WHERE id = ANY(@ids::bigint[]) AND deleted_at IS NOT NULL;

-- name: CanReadNode :one
SELECT EXISTS (
  SELECT 1 FROM nodes n
  WHERE n.id = @node_id::bigint
  AND n.deleted_at IS NULL
  AND (
  n.owner_id = @user_id::bigint
  OR EXISTS (
  SELECT 1 FROM nodes a
  JOIN permissions p ON p.node_id = a.id
  WHERE a.path @> n.path
  AND p.principal_type = 'user'
  AND p.principal_id = @user_id::bigint
  )
  )
  ) AS allowed;

-- name: CanWriteNode :one
SELECT EXISTS (
  SELECT 1 FROM nodes n
  WHERE n.id = @node_id::bigint
  AND n.deleted_at IS NULL
  AND (
  n.owner_id = @user_id::bigint
  OR EXISTS (
  SELECT 1 FROM nodes a
  JOIN permissions p ON p.node_id = a.id
  WHERE a.path @> n.path
  AND p.principal_type = 'user'
  AND p.principal_id = @user_id::bigint
  AND p.role = 'editor'
  )
  )
  ) AS allowed;

-- name: FilterReadableNodeIDs :many
SELECT n.id
  FROM nodes n
  WHERE n.id = ANY(@ids::bigint[])
  AND n.deleted_at IS NULL
  AND (
  n.owner_id = @user_id::bigint
  OR EXISTS (
  SELECT 1 FROM nodes a
  JOIN permissions p ON p.node_id = a.id
  WHERE a.path @> n.path
  AND p.principal_type = 'user'
  AND p.principal_id = @user_id::bigint
  )
  );

-- name: ListSharedWithUser :many
SELECT n.id, n.kind, n.name, n.size_bytes, n.mime_type, n.modified_at, p.role
  FROM permissions p
  JOIN nodes n ON n.id = p.node_id
  WHERE p.principal_type = 'user'
  AND p.principal_id = @user_id::bigint
  AND n.deleted_at IS NULL
  ORDER BY n.name, n.id;

-- name: FindListColumnMismatches :many
SELECT n.id
  FROM nodes n
  JOIN file_versions v ON v.id = n.current_version_id
  JOIN blobs b ON b.id = v.blob_id
  WHERE n.size_bytes IS DISTINCT FROM b.size_bytes
  OR n.mime_type  IS DISTINCT FROM b.mime_type
  LIMIT @batch::int;

-- name: ListChildFolders :many
SELECT id, name, has_acl, icon, color, modified_at
  FROM nodes
  WHERE parent_id = @parent_id::bigint
  AND kind = 'folder'
  AND deleted_at IS NULL
  ORDER BY name, id;

-- name: ListChildFiles :many
SELECT id, name, size_bytes, mime_type, modified_at, has_acl
  FROM nodes
  WHERE parent_id = @parent_id::bigint
  AND kind = 'file'
  AND deleted_at IS NULL
  AND (name, id) > (@after_name::text, @after_id::bigint)
  ORDER BY name, id
  LIMIT @page_size::int;

-- name: ListRootFolders :many
SELECT c.id, c.name, c.has_acl, c.icon, c.color, c.modified_at
  FROM nodes r
  JOIN nodes c ON c.parent_id = r.id
  WHERE r.owner_id = @owner_id::bigint
  AND r.kind = 'root'
  AND c.kind = 'folder'
  AND c.deleted_at IS NULL
  ORDER BY c.name, c.id;

-- name: ListRootFiles :many
SELECT c.id, c.name, c.size_bytes, c.mime_type, c.modified_at, c.has_acl
  FROM nodes r
  JOIN nodes c ON c.parent_id = r.id
  WHERE r.owner_id = @owner_id::bigint
  AND r.kind = 'root'
  AND c.kind = 'file'
  AND c.deleted_at IS NULL
  AND (c.name, c.id) > (@after_name::text, @after_id::bigint)
  ORDER BY c.name, c.id
  LIMIT @page_size::int;

-- name: FindShareRoot :one
SELECT a.id
  FROM nodes target
  JOIN nodes a ON a.path @> target.path
  JOIN permissions p ON p.node_id = a.id
  WHERE target.id = @node_id::bigint
  AND p.principal_type = 'user'
  AND p.principal_id = @user_id::bigint
  ORDER BY nlevel(a.path)
  LIMIT 1;
