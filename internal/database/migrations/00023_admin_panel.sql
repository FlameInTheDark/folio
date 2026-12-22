-- +goose Up
ALTER TABLE users ADD COLUMN disabled_at TIMESTAMPTZ;

CREATE TABLE instance_settings
(
    id         SMALLINT PRIMARY KEY CHECK (id = 1),
    settings   JSONB NOT NULL,
    version    INTEGER NOT NULL DEFAULT 0,
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invitations
(
    id           BIGINT PRIMARY KEY,
    email        TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    system_admin BOOLEAN NOT NULL DEFAULT FALSE,
    created_by   BIGINT NOT NULL REFERENCES users(id),
    expires_at   TIMESTAMPTZ NOT NULL,
    accepted_at  TIMESTAMPTZ,
    accepted_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    revoked_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX invitations_pending_email_idx
    ON invitations (email)
    WHERE accepted_at IS NULL AND revoked_at IS NULL;

CREATE INDEX invitations_created_idx
    ON invitations (created_at DESC, id DESC);

CREATE TABLE admin_audit_log
(
    id          BIGINT PRIMARY KEY,
    actor_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    action      TEXT NOT NULL,
    target_type TEXT NOT NULL DEFAULT '',
    target_id   TEXT NOT NULL DEFAULT '',
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX admin_audit_log_created_idx
    ON admin_audit_log (created_at DESC, id DESC);

CREATE TABLE ai_providers
(
    id                  BIGINT PRIMARY KEY,
    kind                TEXT NOT NULL,
    name                TEXT NOT NULL,
    base_url            TEXT NOT NULL,
    api_key_ciphertext  TEXT,
    api_key_last4       TEXT NOT NULL DEFAULT '',
    enabled             BOOLEAN NOT NULL DEFAULT TRUE,
    options             JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ai_providers_kind_idx ON ai_providers (kind);

-- +goose Down
DROP TABLE ai_providers;
DROP TABLE admin_audit_log;
DROP TABLE invitations;
DROP TABLE instance_settings;
ALTER TABLE users DROP COLUMN disabled_at;
