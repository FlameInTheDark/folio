-- +goose Up
ALTER TABLE nodes ADD COLUMN icon TEXT;
ALTER TABLE nodes ADD COLUMN color TEXT;

-- +goose Down
ALTER TABLE nodes DROP COLUMN icon;
ALTER TABLE nodes DROP COLUMN color;
