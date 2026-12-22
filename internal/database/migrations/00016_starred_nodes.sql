-- +goose Up
CREATE TABLE starred_nodes (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    node_id    BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, node_id)
);

CREATE INDEX starred_nodes_user_created_idx ON starred_nodes (user_id, created_at DESC);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION cleanup_deleted_node_marks() RETURNS trigger AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL THEN
        DELETE FROM recent_files WHERE node_id = NEW.id;
        DELETE FROM favorite_folders WHERE node_id = NEW.id;
        DELETE FROM starred_nodes WHERE node_id = NEW.id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose Down
DROP TABLE starred_nodes;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION cleanup_deleted_node_marks() RETURNS trigger AS $$
BEGIN
    IF NEW.deleted_at IS NOT NULL THEN
        DELETE FROM recent_files WHERE node_id = NEW.id;
        DELETE FROM favorite_folders WHERE node_id = NEW.id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
