-- +goose Up
ALTER TABLE chunks
    ADD COLUMN content TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE chunks
    DROP COLUMN IF EXISTS content;
