-- +goose Up
-- +goose StatementBegin
-- A closed task is done without being completed. It keeps the time it
-- was closed in `completed_at`, which becomes the time a task was done
-- (completed or closed): every query counting done work counts closed
-- tasks too. `closed` tells the two apart; it needs `completed_at`.
ALTER TABLE tasks ADD COLUMN closed BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE tasks
    ADD CONSTRAINT tasks_closed_done_check CHECK (NOT closed OR completed_at IS NOT NULL);

-- Activities closing or reopening a closed task.
ALTER TYPE project_activity_action ADD VALUE IF NOT EXISTS 'close';

-- A task thread can be opened on a closing too.
ALTER TABLE documents_threads DROP CONSTRAINT IF EXISTS documents_threads_change_check;

ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_change_check CHECK (
        (change_kind IS NULL AND change_status IS NULL AND change_status_name IS NULL)
        OR (
            task IS NOT NULL
            AND change_kind IN ('status', 'complete', 'close', 'reopen', 'archive', 'unarchive')
            AND (change_status IS NULL) = (change_status_name IS NULL)
        )
    );
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM documents_threads WHERE change_kind = 'close';

ALTER TABLE documents_threads DROP CONSTRAINT IF EXISTS documents_threads_change_check;

ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_change_check CHECK (
        (change_kind IS NULL AND change_status IS NULL AND change_status_name IS NULL)
        OR (
            task IS NOT NULL
            AND change_kind IN ('status', 'complete', 'reopen', 'archive', 'unarchive')
            AND (change_status IS NULL) = (change_status_name IS NULL)
        )
    );

DELETE FROM projects_activities WHERE action IN ('close');

ALTER TYPE project_activity_action RENAME TO project_activity_action_old;

CREATE TYPE project_activity_action AS ENUM (
    'create',
    'update',
    'archive',
    'comment',
    'complete',
    'delete'
);

ALTER TABLE projects_activities
    ALTER COLUMN action TYPE project_activity_action
    USING action::TEXT::project_activity_action;

DROP TYPE project_activity_action_old;

ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_closed_done_check;

ALTER TABLE tasks DROP COLUMN IF EXISTS closed;
-- +goose StatementEnd
