-- +goose Up
CREATE TABLE users
(
    id BIGSERIAL PRIMARY KEY,
    kratos_id UUID NOT NULL UNIQUE,
    name TEXT NOT NULL,
    email TEXT UNIQUE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_user_kratos_id ON users (kratos_id);

-- +goose Down
DROP TABLE users;
