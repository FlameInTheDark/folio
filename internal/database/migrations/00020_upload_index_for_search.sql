-- +goose Up
ALTER TABLE upload_sessions
    ADD COLUMN index_for_search BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE upload_sessions
    DROP COLUMN IF EXISTS index_for_search;
