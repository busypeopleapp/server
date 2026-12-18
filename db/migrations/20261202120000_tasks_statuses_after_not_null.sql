-- +goose Up
-- +goose StatementBegin
-- A status reachable only from todo has no predecessors: an empty list,
-- never NULL, so clients always get an array.
UPDATE tasks_statuses SET after_statuses = '{}' WHERE after_statuses IS NULL;
ALTER TABLE tasks_statuses ALTER COLUMN after_statuses SET DEFAULT '{}';
ALTER TABLE tasks_statuses ALTER COLUMN after_statuses SET NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE tasks_statuses ALTER COLUMN after_statuses DROP NOT NULL;
ALTER TABLE tasks_statuses ALTER COLUMN after_statuses DROP DEFAULT;
-- +goose StatementEnd
