-- +goose Up
-- A page's link to a task comes from a linked to-do (`from_todo`), kept in
-- step with the page's content on each version, or was made by hand.
ALTER TABLE documents_tasks ADD COLUMN IF NOT EXISTS from_todo BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE documents_tasks DROP COLUMN IF EXISTS from_todo;
