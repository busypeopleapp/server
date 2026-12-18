-- +goose Up
-- +goose StatementBegin
-- A member's open tasks across projects (Home's "my tasks", its counts),
-- read on every Home load.
CREATE INDEX IF NOT EXISTS tasks_assignee_open_index ON tasks (assignee, due_date)
    WHERE assignee IS NOT NULL AND completed_at IS NULL AND archived_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS tasks_assignee_open_index;
-- +goose StatementEnd
