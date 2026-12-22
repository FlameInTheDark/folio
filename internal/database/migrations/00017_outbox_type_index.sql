-- +goose Up
CREATE INDEX outbox_type_ready_idx ON outbox (event_type, available_at, id) WHERE processed_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS outbox_type_ready_idx;
