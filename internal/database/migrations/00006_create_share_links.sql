-- +goose Up
CREATE TABLE share_links
(
    id BIGSERIAL PRIMARY KEY,
    node_id BIGINT NOT NULL REFERENCES nodes(id),
    token_hash TEXT UNIQUE NOT NULL,
    role TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE share_links;
