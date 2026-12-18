-- +goose Up
-- +goose StatementBegin

-- The number of a task topic's task ("#123"), for links to it. Task numbers
-- never change.
ALTER TABLE chats ADD COLUMN IF NOT EXISTS subject_number BIGINT NULL;

UPDATE chats c
SET subject_number = t.number
FROM tasks t
WHERE c.subject_type = 'task' AND t.id = c.subject_id;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats DROP COLUMN IF EXISTS subject_number;
-- +goose StatementEnd
