-- +goose Up
CREATE TABLE recent_files (
    user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    node_id   BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    opened_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, node_id)
);

CREATE INDEX recent_files_user_opened_idx ON recent_files (user_id, opened_at DESC);

CREATE TABLE favorite_folders (
    user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    node_id   BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, node_id)
);

CREATE INDEX favorite_folders_user_created_idx ON favorite_folders (user_id, created_at);

-- +goose StatementBegin
CREATE FUNCTION cleanup_deleted_node_marks() RETURNS trigger AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL THEN
        DELETE FROM recent_files WHERE node_id = NEW.id;
        DELETE FROM favorite_folders WHERE node_id = NEW.id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER nodes_cleanup_deleted_marks
    AFTER UPDATE OF deleted_at ON nodes
    FOR EACH ROW
    WHEN (NEW.deleted_at IS NOT NULL)
    EXECUTE FUNCTION cleanup_deleted_node_marks();

-- +goose Down
DROP TRIGGER IF EXISTS nodes_cleanup_deleted_marks ON nodes;
DROP FUNCTION IF EXISTS cleanup_deleted_node_marks();
DROP TABLE favorite_folders;
DROP TABLE recent_files;
