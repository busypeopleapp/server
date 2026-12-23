-- +goose Up
-- +goose StatementBegin
-- Whether a task reaching the status is completed, and reopened when it
-- leaves it for one that does not complete. The admins of the project (or
-- of the group) choose it; existing statuses complete nothing, as before.
ALTER TABLE tasks_statuses ADD COLUMN completes BOOLEAN NOT NULL DEFAULT FALSE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE tasks_statuses DROP COLUMN IF EXISTS completes;
-- +goose StatementEnd
