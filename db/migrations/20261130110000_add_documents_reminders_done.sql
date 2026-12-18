-- +goose Up
-- +goose StatementBegin
-- A to-do reminder tells whether its to-do is done (internal/pkg/documents):
-- checked in the page, or its linked task completed. Kept by saves and by
-- task completions; null for the other sources. task is the to-do's
-- linked task.
ALTER TABLE documents_reminders
    ADD COLUMN done BOOLEAN NULL,
    ADD COLUMN task UUID    NULL;

UPDATE documents_reminders SET done = FALSE WHERE source = 'todo';
UPDATE documents_reminders SET task = split_part(mention_key, '|', 4)::UUID
WHERE source = 'todo' AND split_part(mention_key, '|', 4) <> '';

ALTER TABLE documents_reminders
    ADD CONSTRAINT documents_reminders_done_check CHECK ((done IS NULL) = (source <> 'todo'));

-- The reminders of a task's to-dos, to follow its completion.
CREATE INDEX IF NOT EXISTS documents_reminders_task_index ON documents_reminders(task) WHERE task IS NOT NULL;
-- +goose StatementEnd

-- +goose StatementBegin
-- documents_reminder_due is when a reminder is due: at its time in its zone
-- (else the member's, the workspace's, then UTC), or at 9:00 in the
-- member's time zone (else the workspace's, then UTC) without a time, as
-- the reminders job sends them. An unknown zone name falls to the next.
CREATE OR REPLACE FUNCTION documents_reminder_due(
    day DATE, at TIME, zone TEXT, user_zone TEXT, workspace_zone TEXT
) RETURNS TIMESTAMPTZ
LANGUAGE plpgsql STABLE AS $$
DECLARE
    z TEXT;
BEGIN
    FOREACH z IN ARRAY ARRAY[CASE WHEN at IS NULL THEN NULL ELSE zone END, user_zone, workspace_zone] LOOP
        IF z IS NOT NULL AND z <> '' THEN
            BEGIN
                RETURN (day + COALESCE(at, TIME '09:00')) AT TIME ZONE z;
            EXCEPTION WHEN invalid_parameter_value THEN
                NULL;
            END;
        END IF;
    END LOOP;
    RETURN (day + COALESCE(at, TIME '09:00')) AT TIME ZONE 'UTC';
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS documents_reminder_due(DATE, TIME, TEXT, TEXT, TEXT);
DROP INDEX IF EXISTS documents_reminders_task_index;
ALTER TABLE documents_reminders DROP CONSTRAINT IF EXISTS documents_reminders_done_check;
ALTER TABLE documents_reminders DROP COLUMN task, DROP COLUMN done;
-- +goose StatementEnd
