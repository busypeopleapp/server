-- +goose Up
-- +goose StatementBegin

-- A deleted workspace is kept, hidden from its members, until the purge
-- job deletes it for good: `deleted_at` is when it was deleted, NULL while
-- it is in use. The purge job looks the deleted ones up by that date.
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL;

CREATE INDEX IF NOT EXISTS workspaces_deleted_at_index
    ON workspaces(deleted_at)
    WHERE deleted_at IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS workspaces_deleted_at_index;
ALTER TABLE workspaces DROP COLUMN IF EXISTS deleted_at;

-- +goose StatementEnd
