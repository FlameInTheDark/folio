-- +goose Up
ALTER TABLE nodes
    ADD COLUMN indexed_at TIMESTAMPTZ;

ALTER TABLE folder_policies
    ADD COLUMN reingest_on_update BOOLEAN;

-- +goose Down
ALTER TABLE folder_policies
    DROP COLUMN IF EXISTS reingest_on_update;

ALTER TABLE nodes
    DROP COLUMN IF EXISTS indexed_at;
