-- +goose Up
-- +goose StatementBegin

-- Whether a board shows the implicit todo column (tasks with no status).
-- Defaults to TRUE, so existing boards keep showing it.
ALTER TABLE projects_boards ADD COLUMN include_todo BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE projects_boards DROP COLUMN IF EXISTS include_todo;
-- +goose StatementEnd
