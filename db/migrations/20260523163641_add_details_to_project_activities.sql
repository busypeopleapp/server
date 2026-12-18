-- +goose Up
-- +goose StatementBegin

-- `details` is a free-form text discriminator paired with the
-- (subject, subject_id) tuple. It carries the *kind* of change for
-- update-style activities — e.g. `"status"` when a task's status
-- changed, `"due_date"` when its due date moved, `"description"` when
-- the task description doc was edited. NULL means "no further
-- detail" (the action is self-describing — create, archive, delete).

ALTER TABLE projects_activities ADD COLUMN details TEXT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE projects_activities DROP COLUMN details;

-- +goose StatementEnd
