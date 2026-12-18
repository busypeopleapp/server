-- +goose Up
-- +goose StatementBegin
-- Every reminder can be done (internal/pkg/documents): its member marks it
-- done, or, for a to-do's, its to-do is checked or its task completed.
-- done_at is when it was.
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_done_check;

UPDATE documents_reminders SET done = FALSE WHERE done IS NULL;

ALTER TABLE documents_reminders
    ALTER COLUMN done SET DEFAULT FALSE,
    ALTER COLUMN done SET NOT NULL,
    ADD COLUMN done_at TIMESTAMPTZ NULL;

UPDATE documents_reminders SET done_at = NOW() WHERE done;

ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_done_at_check CHECK (done = (done_at IS NOT NULL));

-- A member's done reminders, latest first.
CREATE INDEX IF NOT EXISTS documents_reminders_done_index ON documents_reminders(workspace, "user", done_at DESC)
    WHERE done;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS documents_reminders_done_index;
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_done_at_check;
ALTER TABLE documents_reminders DROP COLUMN done_at, ALTER COLUMN done DROP NOT NULL, ALTER COLUMN done DROP DEFAULT;
UPDATE documents_reminders SET done = NULL WHERE source <> 'todo';
ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_done_check CHECK ((done IS NULL) = (source <> 'todo'));
-- +goose StatementEnd
