-- +goose Up
CREATE TABLE webdav_credentials
(
    id            BIGINT PRIMARY KEY,
    user_id       BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    label         TEXT NOT NULL,
    password_hash TEXT NOT NULL UNIQUE,
    read_only     BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at  TIMESTAMPTZ
);

CREATE INDEX webdav_credentials_user_idx ON webdav_credentials (user_id, created_at DESC);

CREATE TABLE node_locks
(
    id          BIGINT PRIMARY KEY,
    node_id     BIGINT REFERENCES nodes (id) ON DELETE CASCADE,
    owner_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_by  BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token       TEXT NOT NULL,
    source      TEXT NOT NULL CHECK (source IN ('webdav', 'wopi')),
    root_path   TEXT NOT NULL DEFAULT '',
    shared      BOOLEAN NOT NULL DEFAULT FALSE,
    recursive   BOOLEAN NOT NULL DEFAULT FALSE,
    owner_xml   TEXT NOT NULL DEFAULT '',
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX node_locks_webdav_token_idx ON node_locks (token) WHERE source = 'webdav';
CREATE UNIQUE INDEX node_locks_wopi_node_idx ON node_locks (node_id) WHERE source = 'wopi';
CREATE INDEX node_locks_node_idx ON node_locks (node_id);
CREATE INDEX node_locks_owner_idx ON node_locks (owner_id);
CREATE INDEX node_locks_expires_idx ON node_locks (expires_at);

DROP TABLE wopi_locks;

-- +goose Down
CREATE TABLE wopi_locks
(
    node_id    BIGINT PRIMARY KEY REFERENCES nodes (id) ON DELETE CASCADE,
    lock_id    TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX wopi_locks_expires_idx ON wopi_locks (expires_at);

DROP TABLE node_locks;
DROP TABLE webdav_credentials;
