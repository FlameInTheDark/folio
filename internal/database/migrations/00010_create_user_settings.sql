-- +goose Up
CREATE TABLE user_settings (
    user_id BIGINT PRIMARY KEY,
    settings JSONB NOT NULL,
    version INTEGER NOT NULL
);

-- +goose Down
DROP TABLE user_settings;
