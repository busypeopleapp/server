-- +goose Up
-- +goose StatementBegin

-- What a topic last synced from its subject (see
-- internal/pkg/chats/README.md), e.g. a task's assignee: a new assignee joins the topic, while someone
-- who left is not added back on every change of the task.
ALTER TABLE chats ADD COLUMN IF NOT EXISTS subject_sync JSONB NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats DROP COLUMN IF EXISTS subject_sync;
-- +goose StatementEnd
