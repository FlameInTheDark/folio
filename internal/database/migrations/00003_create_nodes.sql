-- +goose Up
CREATE EXTENSION IF NOT EXISTS ltree;

CREATE TYPE node_kind AS ENUM ('root', 'folder', 'file');

CREATE TABLE nodes (
    id                 BIGINT PRIMARY KEY,
    owner_id           BIGINT NOT NULL REFERENCES users(id),
    parent_id          BIGINT REFERENCES nodes(id),
    name               TEXT NOT NULL,
    kind               node_kind NOT NULL,
    path               LTREE NOT NULL,
    current_version_id BIGINT,
    deleted_at         TIMESTAMPTZ,

    CHECK ((kind = 'root') = (parent_id IS NULL)),
    CHECK (kind = 'file' OR current_version_id IS NULL)
    );

CREATE UNIQUE INDEX one_root_per_user ON nodes (owner_id) WHERE kind = 'root';
CREATE UNIQUE INDEX unique_name_in_folder ON nodes (parent_id, name) WHERE deleted_at IS NULL;

-- +goose Down
DROP TABLE nodes;
DROP TYPE node_kind;
