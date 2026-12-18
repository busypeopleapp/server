-- +goose Up
-- +goose StatementBegin

-- When the project was archived; an archived project is read-only.
ALTER TABLE projects ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE projects DROP COLUMN IF EXISTS archived_at;

-- +goose StatementEnd
