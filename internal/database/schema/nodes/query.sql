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

-- name: ListRecentFiles :many
SELECT n.id, n.name, n.size_bytes, n.mime_type, n.modified_at, n.has_acl, n.indexed_at,
  v.index_status::text AS index_status, r.opened_at
  FROM recent_files r
  JOIN nodes n ON n.id = r.node_id
  JOIN file_versions v ON v.id = n.current_version_id
  WHERE r.user_id = @user_id::bigint
  AND n.kind = 'file'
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
  ORDER BY r.opened_at DESC
  LIMIT @page_size::int;

-- name: RecordRecentFile :exec
INSERT INTO recent_files (user_id, node_id, opened_at)
  VALUES (@user_id::bigint, @node_id::bigint, now())
  ON CONFLICT (user_id, node_id) DO UPDATE
  SET opened_at = now();

-- name: TrimRecentFiles :exec
DELETE FROM recent_files
  WHERE user_id = @user_id::bigint
  AND node_id NOT IN (
    SELECT node_id FROM recent_files
    WHERE user_id = @user_id::bigint
    ORDER BY opened_at DESC
    LIMIT @keep::int
  );

-- name: ListFavoriteFolders :many
SELECT n.id, n.name, n.has_acl, n.icon, n.color, n.modified_at
  FROM favorite_folders f
  JOIN nodes n ON n.id = f.node_id
  WHERE f.user_id = @user_id::bigint
  AND n.kind = 'folder'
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
  ORDER BY f.created_at ASC;

-- name: AddFavoriteFolder :exec
INSERT INTO favorite_folders (user_id, node_id)
  VALUES (@user_id::bigint, @node_id::bigint)
  ON CONFLICT (user_id, node_id) DO NOTHING;

-- name: RemoveFavoriteFolder :exec
DELETE FROM favorite_folders
  WHERE user_id = @user_id::bigint
  AND node_id = @node_id::bigint;

-- name: ListStarredNodes :many
SELECT n.id, n.kind, n.name, n.size_bytes, n.mime_type, n.modified_at, n.has_acl, n.icon, n.color, n.indexed_at,
  COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status
  FROM starred_nodes s
  JOIN nodes n ON n.id = s.node_id
  LEFT JOIN file_versions v ON v.id = n.current_version_id
  WHERE s.user_id = @user_id::bigint
  AND n.kind IN ('file', 'folder')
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
  ORDER BY s.created_at DESC;

-- name: AddStarredNode :exec
INSERT INTO starred_nodes (user_id, node_id)
  VALUES (@user_id::bigint, @node_id::bigint)
  ON CONFLICT (user_id, node_id) DO NOTHING;

-- name: RemoveStarredNode :exec
DELETE FROM starred_nodes
  WHERE user_id = @user_id::bigint
  AND node_id = @node_id::bigint;

-- name: GetReadableNodesByIDs :many
SELECT n.id, n.kind, n.name, n.size_bytes, n.mime_type, n.modified_at, n.has_acl, n.icon, n.color, n.indexed_at,
  COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status
  FROM nodes n
  LEFT JOIN file_versions v ON v.id = n.current_version_id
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

-- name: ListAllChildren :many
SELECT * FROM nodes
  WHERE parent_id = @parent_id::bigint
  AND deleted_at IS NULL
  ORDER BY kind, name, id;

-- name: ListAllSubtreeNodes :many
SELECT * FROM nodes
  WHERE path <@ @path::ltree
  AND deleted_at IS NULL
  ORDER BY nlevel(path), kind, name, id;

-- name: GetSubtreeFilesForCopy :many
SELECT n.id, n.name, n.path, n.mime_type, n.size_bytes,
  b.id AS blob_id, b.owner_id AS blob_owner_id, b.s3_key, b.size_bytes AS blob_size, b.mime_type AS blob_mime
  FROM nodes n
  JOIN file_versions v ON v.id = n.current_version_id
  JOIN blobs b ON b.id = v.blob_id
  WHERE n.path <@ @path::ltree
  AND n.kind = 'file'
  AND n.deleted_at IS NULL
  ORDER BY nlevel(n.path), n.path;

-- name: BumpNodeModified :exec
UPDATE nodes
  SET modified_at = now()
  WHERE id = @id::bigint;

-- name: RenameNodeAndKeepParent :one
UPDATE nodes
  SET name = @name::text,
      modified_at = now()
  WHERE id = @id::bigint AND kind <> 'root'
  RETURNING *;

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

-- name: MarkSubtreeFilesIndexPending :exec
UPDATE file_versions v
  SET index_status = 'pending'
  FROM nodes n
  WHERE v.id = n.current_version_id
  AND n.path <@ @path::ltree
  AND n.kind = 'file'
  AND n.deleted_at IS NULL;

-- name: ListTrash :many
SELECT n.id, n.kind, n.name, n.size_bytes, n.mime_type, n.modified_at, n.has_acl, n.icon, n.color,
  n.deleted_at, n.purge_after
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

-- name: UpsertSubtreeFileIndexEvents :many
INSERT INTO outbox (id, event_type, aggregate_id, payload)
SELECT -n.id, 'file_index', n.id, jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id)
  FROM nodes n
  WHERE n.path <@ @path::ltree
  AND n.kind = 'file'
  ON CONFLICT (id) DO UPDATE
  SET processed_at = NULL,
  attempts = 0,
  available_at = now(),
  last_error = NULL
  RETURNING id;

-- name: UpsertSubtreeFileIngestEvents :many
INSERT INTO outbox (id, event_type, aggregate_id, payload)
SELECT -(n.id * 2), 'file_ingest', n.id, jsonb_build_object('node_id', n.id, 'owner_id', n.owner_id)
  FROM nodes n
  WHERE n.path <@ @path::ltree
  AND n.kind = 'file'
  ON CONFLICT (id) DO UPDATE
  SET processed_at = NULL,
  attempts = 0,
  available_at = now(),
  last_error = NULL
  RETURNING id;

-- name: GetOwnedActiveFilesByIDs :many
SELECT n.id, n.owner_id, n.parent_id, n.name, n.path, n.size_bytes, n.mime_type,
  n.modified_at, n.current_version_id,
  COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status
  FROM nodes n
  LEFT JOIN file_versions v ON v.id = n.current_version_id
  WHERE n.id = ANY(@ids::bigint[])
  AND n.owner_id = @owner_id::bigint
  AND n.kind = 'file'
  AND n.deleted_at IS NULL;

-- name: GetNodeIndexStatusesByIDs :many
SELECT n.id, COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status
  FROM nodes n
  LEFT JOIN file_versions v ON v.id = n.current_version_id
  WHERE n.id = ANY(@ids::bigint[]);

-- name: ListSubtreeFileIDs :many
SELECT id FROM nodes
  WHERE path <@ @path::ltree
  AND kind = 'file'
  AND deleted_at IS NULL;

-- name: ListSubtreePurgeBlobs :many
SELECT DISTINCT b.id, b.owner_id, b.s3_key, b.size_bytes
  FROM nodes n
  JOIN file_versions v ON v.node_id = n.id
  JOIN blobs b ON b.id = v.blob_id
  WHERE n.path <@ @path::ltree
  AND NOT EXISTS (
  SELECT 1
  FROM file_versions v2
  JOIN nodes n2 ON n2.id = v2.node_id
  WHERE v2.blob_id = b.id
  AND NOT (n2.path <@ @path::ltree)
  );

-- name: DeleteSubtreeFileVersions :exec
DELETE FROM file_versions
  WHERE node_id IN (
  SELECT id FROM nodes
  WHERE path <@ @path::ltree AND kind = 'file'
  );

-- name: DeletePurgeBlobs :exec
DELETE FROM blobs
  WHERE id = ANY(@ids::bigint[]);

-- name: DecrementStorageUsage :exec
UPDATE storage_usage
  SET used_bytes = GREATEST(0, used_bytes - @amount::bigint)
  WHERE owner_id = @owner_id::bigint;

-- name: DeleteUploadSessionsForSubtree :exec
DELETE FROM upload_sessions
  WHERE node_id IN (
  SELECT id FROM nodes
  WHERE path <@ @path::ltree
  )
  OR parent_id IN (
  SELECT id FROM nodes
  WHERE path <@ @path::ltree
  );

-- name: DeleteSubtreeNodes :exec
DELETE FROM nodes
  WHERE path <@ @path::ltree AND kind <> 'root';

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
SELECT n.id, n.kind, n.name, n.size_bytes, n.mime_type, n.modified_at, n.has_acl, n.icon, n.color, n.indexed_at,
  COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status,
  n.parent_id, n.owner_id, u.name AS owner_name, u.email AS owner_email,
  p.role::text AS role
  FROM permissions p
  JOIN nodes n ON n.id = p.node_id
  JOIN users u ON u.id = n.owner_id
  LEFT JOIN file_versions v ON v.id = n.current_version_id
  WHERE p.principal_type = 'user'
  AND p.principal_id = @user_id::bigint
  AND n.deleted_at IS NULL
  ORDER BY n.name, n.id;

-- name: GetUserProfileByID :one
SELECT id, name, email, system_admin, disabled_at
FROM users
WHERE id = @id::bigint
LIMIT 1;

-- name: FindShareUserByEmail :one
SELECT id, name, email, disabled_at
FROM users
WHERE lower(email) = lower(@email::text)
LIMIT 1;

-- name: ListNodeShares :many
SELECT p.id, p.principal_id, p.role::text AS role, u.name, u.email
FROM permissions p
JOIN users u ON u.id = p.principal_id
WHERE p.node_id = @node_id::bigint
  AND p.principal_type = 'user'
ORDER BY u.name, u.email, u.id;

-- name: UpsertNodeShare :one
INSERT INTO permissions (id, node_id, principal_type, principal_id, role)
VALUES (@id::bigint, @node_id::bigint, 'user'::principal_type, @principal_id::bigint, @role::share_role)
ON CONFLICT (node_id, principal_type, principal_id)
DO UPDATE SET role = EXCLUDED.role
RETURNING id, node_id, principal_type, principal_id, role::text AS role;

-- name: DeleteNodeShare :execrows
DELETE FROM permissions
WHERE node_id = @node_id::bigint
  AND principal_type = 'user'
  AND principal_id = @principal_id::bigint;

-- name: GetEffectiveShareRole :one
SELECT CASE WHEN bool_or(p.role = 'editor') THEN 'editor' ELSE 'viewer' END::text AS role
FROM nodes target
JOIN nodes a ON a.path @> target.path
JOIN permissions p ON p.node_id = a.id
WHERE target.id = @node_id::bigint
  AND p.principal_type = 'user'
  AND p.principal_id = @user_id::bigint
HAVING count(*) > 0;

-- name: CreateShareLink :one
INSERT INTO share_links (id, node_id, token_hash, role, mode, expires_at, created_by)
VALUES (@id::bigint, @node_id::bigint, @token_hash::text, @role::share_role,
        @mode::text, sqlc.narg('expires_at')::timestamptz, @created_by::bigint)
RETURNING *;

-- name: ListShareLinksForNode :many
SELECT *
FROM share_links
WHERE node_id = @node_id::bigint
ORDER BY created_at DESC, id DESC;

-- name: GetShareLinkByTokenHash :one
SELECT *
FROM share_links
WHERE token_hash = @token_hash::text
LIMIT 1;

-- name: DeleteShareLink :execrows
DELETE FROM share_links
WHERE id = @id::bigint
  AND node_id = @node_id::bigint;

-- name: IsNodeInSubtree :one
SELECT EXISTS (
    SELECT 1
    FROM nodes child
    JOIN nodes root ON root.id = @root_id::bigint
    WHERE child.id = @node_id::bigint
      AND child.deleted_at IS NULL
      AND root.deleted_at IS NULL
      AND child.path <@ root.path
) AS allowed;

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
SELECT n.id, n.name, n.size_bytes, n.mime_type, n.modified_at, n.has_acl, n.indexed_at,
  v.index_status::text AS index_status
  FROM nodes n
  JOIN file_versions v ON v.id = n.current_version_id
  WHERE n.parent_id = @parent_id::bigint
  AND n.kind = 'file'
  AND n.deleted_at IS NULL
  AND (n.name, n.id) > (@after_name::text, @after_id::bigint)
  ORDER BY n.name, n.id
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
SELECT c.id, c.name, c.size_bytes, c.mime_type, c.modified_at, c.has_acl, c.indexed_at,
  v.index_status::text AS index_status
  FROM nodes r
  JOIN nodes c ON c.parent_id = r.id
  JOIN file_versions v ON v.id = c.current_version_id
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

-- name: ListChildrenForTool :many
SELECT n.id, n.kind, n.name, n.size_bytes, n.mime_type, n.modified_at,
  n.icon, n.color,
  COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status
FROM nodes n
LEFT JOIN file_versions v ON v.id = n.current_version_id
WHERE n.parent_id = @parent_id::bigint
  AND n.deleted_at IS NULL
ORDER BY n.kind, n.name, n.id
LIMIT @page_size::int;

-- name: ListRecentFilesForTool :many
SELECT n.id, n.path, n.name, n.size_bytes, n.mime_type, n.modified_at,
  v.index_status::text AS index_status, r.opened_at
FROM recent_files r
JOIN nodes n ON n.id = r.node_id
JOIN file_versions v ON v.id = n.current_version_id
WHERE r.user_id = @user_id::bigint
  AND n.kind = 'file'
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
ORDER BY r.opened_at DESC
LIMIT @page_size::int;

-- name: ListStarredNodesForTool :many
SELECT n.id, n.kind, n.name, n.path, n.size_bytes, n.mime_type, n.modified_at,
  n.icon, n.color,
  COALESCE(v.index_status, 'skipped'::index_status)::text AS index_status
FROM starred_nodes s
JOIN nodes n ON n.id = s.node_id
LEFT JOIN file_versions v ON v.id = n.current_version_id
WHERE s.user_id = @user_id::bigint
  AND n.kind IN ('file', 'folder')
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
ORDER BY s.created_at DESC
LIMIT @page_size::int;
