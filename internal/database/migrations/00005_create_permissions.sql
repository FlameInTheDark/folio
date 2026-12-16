-- +goose Up
CREATE TABLE permissions
(
    id BIGSERIAL PRIMARY KEY,
    node_id BIGINT NOT NULL REFERENCES nodes(id),
    principal_type TEXT,
    principal_id BIGINT,
    role TEXT
);

-- +goose Down
DROP TABLE permissions;
