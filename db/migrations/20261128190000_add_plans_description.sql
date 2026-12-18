-- +goose Up
-- +goose StatementBegin

-- An optional description of a plan, for instance admins.
ALTER TABLE plans ADD COLUMN IF NOT EXISTS description TEXT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE plans DROP COLUMN IF EXISTS description;

-- +goose StatementEnd
