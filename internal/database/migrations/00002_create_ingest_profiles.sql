-- +goose Up
CREATE TABLE ingest_profiles
(
    id BIGSERIAL PRIMARY KEY,
    owner_id BIGINT NOT NULL REFERENCES users(id),
    name TEXT NOT NULL,
    config JSONB NOT NULL,
    revision INTEGER NOT NULL
);

-- +goose Down
DROP TABLE ingest_profiles;
