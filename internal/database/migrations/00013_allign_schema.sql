-- +goose Up
ALTER TYPE ingest_mode RENAME VALUE 'ingerit' TO 'inherit';

CREATE TYPE index_status   AS ENUM ('pending', 'processing', 'indexed', 'skipped', 'failed');
CREATE TYPE principal_type AS ENUM ('user', 'group');
CREATE TYPE share_role     AS ENUM ('viewer', 'editor');
CREATE TYPE upload_status  AS ENUM ('active', 'completed', 'failed', 'expired');

-- +goose StatementBegin
DO $$
    DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['users', 'ingest_profiles', 'permissions', 'share_links',
    'blobs', 'file_versions', 'chunks']
    LOOP
    EXECUTE format('ALTER TABLE %I ALTER COLUMN id DROP DEFAULT', t);
EXECUTE format('DROP SEQUENCE IF EXISTS %I', t || '_id_seq');
END LOOP;
END $$;
-- +goose StatementEnd

DROP INDEX IF EXISTS idx_user_kratos_id;

ALTER TABLE ingest_profiles
    ALTER COLUMN config   SET DEFAULT '{}',
    ALTER COLUMN revision SET DEFAULT 1,
    ADD CONSTRAINT ingest_profiles_owner_name_key UNIQUE (owner_id, name);

ALTER TABLE blobs ADD COLUMN owner_id BIGINT REFERENCES users(id);

UPDATE blobs b
    SET owner_id = n.owner_id
    FROM file_versions v
    JOIN nodes n ON n.id = v.node_id
    WHERE v.blob_id = b.id;

ALTER TABLE blobs
    ALTER COLUMN owner_id SET NOT NULL,
    ADD CONSTRAINT blobs_size_chk CHECK (size_bytes >= 0);

CREATE INDEX blobs_owner_idx ON blobs (owner_id);

ALTER TABLE file_versions RENAME COLUMN updated_at TO created_at;
ALTER TABLE file_versions ALTER COLUMN created_at SET DEFAULT now();
ALTER TABLE file_versions ALTER COLUMN ingest_profile_id DROP NOT NULL;

ALTER TABLE file_versions
    ALTER COLUMN index_status TYPE index_status
    USING (CASE WHEN index_status IN ('pending', 'processing', 'indexed', 'skipped', 'failed')
    THEN index_status::index_status
    ELSE 'pending'::index_status END);
ALTER TABLE file_versions ALTER COLUMN index_status SET DEFAULT 'pending';
ALTER TABLE file_versions ALTER COLUMN index_status SET NOT NULL;

ALTER TABLE file_versions
    ADD CONSTRAINT file_versions_node_version_key UNIQUE (node_id, version_no);

CREATE INDEX file_versions_blob_idx ON file_versions (blob_id);

ALTER TABLE nodes
    ADD COLUMN size_bytes  BIGINT,
    ADD COLUMN mime_type   TEXT,
    ADD COLUMN modified_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN has_acl     BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN purge_after TIMESTAMPTZ;

UPDATE nodes n
    SET size_bytes  = b.size_bytes,
    mime_type   = b.mime_type,
    modified_at = v.created_at
    FROM file_versions v
    JOIN blobs b ON b.id = v.blob_id
    WHERE n.kind = 'file' AND v.id = n.current_version_id;

UPDATE nodes SET has_acl = true WHERE id IN (SELECT node_id FROM permissions);

-- +goose StatementBegin
DO $$
    DECLARE c record;
BEGIN
    FOR c IN SELECT conname FROM pg_constraint
    WHERE conrelid = 'nodes'::regclass AND contype = 'c'
    LOOP
    EXECUTE format('ALTER TABLE nodes DROP CONSTRAINT %I', c.conname);
END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE nodes
    ADD CONSTRAINT nodes_root_parent_chk CHECK ((kind = 'root') = (parent_id IS NULL)),
    ADD CONSTRAINT nodes_kind_cols_chk CHECK (
    (kind = 'file' AND current_version_id IS NOT NULL
    AND size_bytes IS NOT NULL AND mime_type IS NOT NULL)
    OR
    (kind <> 'file' AND current_version_id IS NULL
    AND size_bytes IS NULL AND mime_type IS NULL)
    ),
    ADD CONSTRAINT nodes_current_version_fk
    FOREIGN KEY (current_version_id) REFERENCES file_versions(id)
    DEFERRABLE INITIALLY DEFERRED;

CREATE INDEX nodes_path_gist         ON nodes USING GIST (path);
CREATE INDEX nodes_children          ON nodes (parent_id, kind, name, id) WHERE deleted_at IS NULL;
CREATE INDEX nodes_children_modified ON nodes (parent_id, modified_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX nodes_trash             ON nodes (owner_id, deleted_at DESC, id DESC) WHERE deleted_at IS NOT NULL;
CREATE INDEX nodes_purge             ON nodes (purge_after) WHERE deleted_at IS NOT NULL;

ALTER TABLE folder_policies
    ALTER COLUMN mode SET DEFAULT 'inherit',
    ALTER COLUMN ingest_profile_id DROP NOT NULL,
    ADD CONSTRAINT folder_policies_node_fk
    FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE,
    ADD CONSTRAINT folder_policies_retention_chk
    CHECK (retention_days IS NULL OR retention_days > 0),
    ADD CONSTRAINT folder_policies_size_chk
    CHECK (max_file_size IS NULL OR max_file_size > 0);

ALTER TABLE folder_policies
    ALTER COLUMN allowed_mimes TYPE TEXT[]
    USING (CASE WHEN allowed_mimes IS NULL OR allowed_mimes = '' THEN NULL
    ELSE string_to_array(allowed_mimes, ',') END);

CREATE INDEX folder_policies_profile_idx ON folder_policies (ingest_profile_id);

ALTER TABLE permissions
    ALTER COLUMN principal_type TYPE principal_type USING principal_type::principal_type,
    ALTER COLUMN role           TYPE share_role     USING role::share_role;

ALTER TABLE permissions
    ALTER COLUMN principal_type SET NOT NULL,
    ALTER COLUMN principal_id   SET NOT NULL,
    ALTER COLUMN role           SET NOT NULL,
    DROP CONSTRAINT permissions_node_id_fkey,
    ADD CONSTRAINT permissions_node_fk
    FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE,
    ADD CONSTRAINT permissions_principal_key
    UNIQUE (node_id, principal_type, principal_id);

CREATE INDEX permissions_principal_idx ON permissions (principal_type, principal_id);

ALTER TABLE share_links
    ALTER COLUMN role TYPE share_role USING role::share_role;

ALTER TABLE share_links
    DROP CONSTRAINT share_links_node_id_fkey,
    ADD CONSTRAINT share_links_node_fk
    FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE;

CREATE INDEX share_links_node_idx ON share_links (node_id);

ALTER TABLE chunks
    ALTER COLUMN page DROP NOT NULL,
    DROP CONSTRAINT chunks_version_id_fkey,
    ADD CONSTRAINT chunks_version_fk
    FOREIGN KEY (version_id) REFERENCES file_versions(id) ON DELETE CASCADE,
    ADD CONSTRAINT chunks_version_ordinal_key UNIQUE (version_id, ordinal);

ALTER TABLE user_settings
    ALTER COLUMN settings SET DEFAULT '{}',
    ALTER COLUMN version  SET DEFAULT 1,
    ADD CONSTRAINT user_settings_user_fk
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

CREATE TABLE storage_usage (
    owner_id       BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    used_bytes     BIGINT NOT NULL DEFAULT 0 CHECK (used_bytes >= 0),
    reserved_bytes BIGINT NOT NULL DEFAULT 0 CHECK (reserved_bytes >= 0),
    quota_bytes    BIGINT CHECK (quota_bytes IS NULL OR quota_bytes >= 0)
    );

CREATE TABLE upload_sessions (
    id             BIGINT PRIMARY KEY,
    owner_id       BIGINT NOT NULL REFERENCES users(id),
    parent_id      BIGINT NOT NULL REFERENCES nodes(id),
    name           TEXT NOT NULL,
    s3_upload_id   TEXT NOT NULL,
    s3_key         TEXT NOT NULL,
    reserved_bytes BIGINT NOT NULL CHECK (reserved_bytes >= 0),
    status         upload_status NOT NULL DEFAULT 'active',
    expires_at     TIMESTAMPTZ NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
    );

CREATE INDEX upload_sessions_expiry_idx ON upload_sessions (expires_at) WHERE status = 'active';

CREATE TABLE outbox (
    id           BIGINT PRIMARY KEY,
    event_type   TEXT NOT NULL,
    aggregate_id BIGINT NOT NULL,
    payload      JSONB NOT NULL DEFAULT '{}',
    attempts     INTEGER NOT NULL DEFAULT 0,
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at TIMESTAMPTZ,
    last_error   TEXT
    );

CREATE INDEX outbox_ready_idx ON outbox (available_at) WHERE processed_at IS NULL;

INSERT INTO storage_usage (owner_id, used_bytes)
    SELECT u.id, COALESCE(SUM(b.size_bytes), 0)
    FROM users u
    LEFT JOIN blobs b ON b.owner_id = u.id
    GROUP BY u.id;

INSERT INTO folder_policies (node_id, mode)
    SELECT id, 'off' FROM nodes WHERE kind = 'root'
    ON CONFLICT (node_id) DO NOTHING;

-- +goose Down
DROP TABLE outbox;
DROP TABLE upload_sessions;
DROP TABLE storage_usage;

ALTER TABLE user_settings
    DROP CONSTRAINT user_settings_user_fk,
    ALTER COLUMN settings DROP DEFAULT,
    ALTER COLUMN version  DROP DEFAULT;

UPDATE chunks SET page = 0 WHERE page IS NULL;
ALTER TABLE chunks
    DROP CONSTRAINT chunks_version_ordinal_key,
    DROP CONSTRAINT chunks_version_fk,
    ADD CONSTRAINT chunks_version_id_fkey FOREIGN KEY (version_id) REFERENCES file_versions(id),
    ALTER COLUMN page SET NOT NULL;

DROP INDEX share_links_node_idx;
ALTER TABLE share_links
    DROP CONSTRAINT share_links_node_fk,
    ADD CONSTRAINT share_links_node_id_fkey FOREIGN KEY (node_id) REFERENCES nodes(id);
ALTER TABLE share_links ALTER COLUMN role TYPE TEXT USING role::text;

DROP INDEX permissions_principal_idx;
ALTER TABLE permissions
    DROP CONSTRAINT permissions_principal_key,
    DROP CONSTRAINT permissions_node_fk,
    ADD CONSTRAINT permissions_node_id_fkey FOREIGN KEY (node_id) REFERENCES nodes(id),
    ALTER COLUMN principal_type DROP NOT NULL,
    ALTER COLUMN principal_id   DROP NOT NULL,
    ALTER COLUMN role           DROP NOT NULL;
ALTER TABLE permissions
    ALTER COLUMN principal_type TYPE TEXT USING principal_type::text,
    ALTER COLUMN role           TYPE TEXT USING role::text;

DROP INDEX folder_policies_profile_idx;
DELETE FROM folder_policies WHERE ingest_profile_id IS NULL;
ALTER TABLE folder_policies
    DROP CONSTRAINT folder_policies_size_chk,
    DROP CONSTRAINT folder_policies_retention_chk,
    DROP CONSTRAINT folder_policies_node_fk,
    ALTER COLUMN mode DROP DEFAULT,
    ALTER COLUMN ingest_profile_id SET NOT NULL;
ALTER TABLE folder_policies
    ALTER COLUMN allowed_mimes TYPE TEXT USING array_to_string(allowed_mimes, ',');

DROP INDEX nodes_purge;
DROP INDEX nodes_trash;
DROP INDEX nodes_children_modified;
DROP INDEX nodes_children;
DROP INDEX nodes_path_gist;
ALTER TABLE nodes
    DROP CONSTRAINT nodes_current_version_fk,
    DROP CONSTRAINT nodes_kind_cols_chk,
    DROP CONSTRAINT nodes_root_parent_chk,
    DROP COLUMN purge_after,
    DROP COLUMN has_acl,
    DROP COLUMN modified_at,
    DROP COLUMN mime_type,
    DROP COLUMN size_bytes;
ALTER TABLE nodes
    ADD CHECK ((kind = 'root') = (parent_id IS NULL)),
    ADD CHECK (kind = 'file' OR current_version_id IS NULL);

DROP INDEX file_versions_blob_idx;
ALTER TABLE file_versions DROP CONSTRAINT file_versions_node_version_key;
ALTER TABLE file_versions
    ALTER COLUMN index_status DROP NOT NULL,
    ALTER COLUMN index_status DROP DEFAULT;
ALTER TABLE file_versions ALTER COLUMN index_status TYPE TEXT USING index_status::text;
DELETE FROM file_versions WHERE ingest_profile_id IS NULL;
ALTER TABLE file_versions ALTER COLUMN ingest_profile_id SET NOT NULL;
ALTER TABLE file_versions ALTER COLUMN created_at DROP DEFAULT;
ALTER TABLE file_versions RENAME COLUMN created_at TO updated_at;

DROP INDEX blobs_owner_idx;
ALTER TABLE blobs DROP CONSTRAINT blobs_size_chk;
ALTER TABLE blobs DROP COLUMN owner_id;

ALTER TABLE ingest_profiles
    DROP CONSTRAINT ingest_profiles_owner_name_key,
    ALTER COLUMN config   DROP DEFAULT,
    ALTER COLUMN revision DROP DEFAULT;

CREATE INDEX idx_user_kratos_id ON users (kratos_id);

-- +goose StatementBegin
DO $$
    DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['users', 'ingest_profiles', 'permissions', 'share_links',
    'blobs', 'file_versions', 'chunks']
    LOOP
    EXECUTE format('CREATE SEQUENCE %I OWNED BY %I.id', t || '_id_seq', t);
EXECUTE format('SELECT setval(%L, COALESCE((SELECT MAX(id) FROM %I), 0) + 1, false)',
    t || '_id_seq', t);
EXECUTE format('ALTER TABLE %I ALTER COLUMN id SET DEFAULT nextval(%L)', t, t || '_id_seq');
END LOOP;
END $$;
-- +goose StatementEnd

ALTER TYPE ingest_mode RENAME VALUE 'inherit' TO 'ingerit';
DROP TYPE upload_status;
DROP TYPE share_role;
DROP TYPE principal_type;
DROP TYPE index_status;
