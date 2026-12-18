-- +goose Up
-- +goose StatementBegin

-- The parent task of a move activity (action update, details "parent"):
-- the task the subject was moved under, NULL when it was made a task of
-- its own. No foreign key: the activity outlives the parent, and readers
-- join tasks to show its number and name while it still exists.

ALTER TABLE projects_activities ADD COLUMN parent UUID NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE projects_activities DROP COLUMN IF EXISTS parent;

-- +goose StatementEnd
