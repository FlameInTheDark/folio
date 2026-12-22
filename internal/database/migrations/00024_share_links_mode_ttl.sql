-- +goose Up
ALTER TABLE share_links
    ADD COLUMN mode       TEXT NOT NULL DEFAULT 'permitted',
    ADD COLUMN created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ALTER COLUMN expires_at DROP NOT NULL;

ALTER TABLE share_links
    ADD CONSTRAINT share_links_mode_chk CHECK (mode IN ('everyone', 'permitted'));

-- +goose Down
ALTER TABLE share_links DROP CONSTRAINT share_links_mode_chk;

ALTER TABLE share_links
    DROP COLUMN created_at,
    DROP COLUMN created_by,
    DROP COLUMN mode,
    ALTER COLUMN expires_at SET NOT NULL;
