-- +goose Up
-- +goose StatementBegin

-- Comments on tasks and sub-tasks (internal/pkg/documents): a thread
-- belongs to a page or to a task, never both. A task thread has no anchor,
-- quote, block or resolution. A thread opened on a status change keeps a
-- snapshot of it (`change_*`): its kind, and the task's status and that
-- status's name right after the change, so it reads the same once the
-- status is renamed or deleted (a NULL status is the implicit "todo",
-- named by the clients).
ALTER TABLE documents_threads ALTER COLUMN document DROP NOT NULL;
ALTER TABLE documents_threads ADD COLUMN task UUID NULL;
ALTER TABLE documents_threads ADD COLUMN change_kind TEXT NULL;
ALTER TABLE documents_threads ADD COLUMN change_status UUID NULL;
ALTER TABLE documents_threads ADD COLUMN change_status_name TEXT NULL;
ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_task_fk
        FOREIGN KEY (task) REFERENCES tasks(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_target_check CHECK (NUM_NONNULLS(document, task) = 1);
ALTER TABLE documents_threads
    ADD CONSTRAINT documents_threads_change_check CHECK (
        (change_kind IS NULL AND change_status IS NULL AND change_status_name IS NULL)
        OR (
            task IS NOT NULL
            AND change_kind IN ('status', 'complete', 'reopen', 'archive', 'unarchive')
            AND (change_status IS NULL) = (change_status_name IS NULL)
        )
    );
CREATE INDEX IF NOT EXISTS documents_threads_task_index
    ON documents_threads(task, created_at) WHERE task IS NOT NULL;

-- The thread of an activity: the one a `comment` activity opened, and the
-- one opened on a status, completion or archiving activity. NULL once the
-- thread is gone.
ALTER TABLE projects_activities ADD COLUMN thread UUID NULL;
ALTER TABLE projects_activities
    ADD CONSTRAINT projects_activities_thread_fk
        FOREIGN KEY (thread) REFERENCES documents_threads(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS projects_activities_thread_index
    ON projects_activities(thread) WHERE thread IS NOT NULL;

-- Emoji reactions to the comments of pages and tasks: one row per member
-- and emoji.
CREATE TABLE IF NOT EXISTS documents_comments_reactions
(
    comment    UUID        NOT NULL,
    "user"     UUID        NOT NULL,
    emoji      TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_comments_reactions
    ADD CONSTRAINT documents_comments_reactions_pk PRIMARY KEY (comment, "user", emoji);
ALTER TABLE documents_comments_reactions
    ADD CONSTRAINT documents_comments_reactions_comment_fk
        FOREIGN KEY (comment) REFERENCES documents_comments(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_comments_reactions
    ADD CONSTRAINT documents_comments_reactions_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_comments_reactions;

DROP INDEX IF EXISTS projects_activities_thread_index;
ALTER TABLE projects_activities DROP COLUMN IF EXISTS thread;

DELETE FROM documents WHERE id IN (
    SELECT c.body FROM documents_comments c
    JOIN documents_threads t ON t.id = c.thread
    WHERE t.task IS NOT NULL
);
DELETE FROM documents_threads WHERE task IS NOT NULL;
DROP INDEX IF EXISTS documents_threads_task_index;
ALTER TABLE documents_threads DROP CONSTRAINT IF EXISTS documents_threads_change_check;
ALTER TABLE documents_threads DROP CONSTRAINT IF EXISTS documents_threads_target_check;
ALTER TABLE documents_threads DROP CONSTRAINT IF EXISTS documents_threads_task_fk;
ALTER TABLE documents_threads
    DROP COLUMN IF EXISTS change_status_name, DROP COLUMN IF EXISTS change_status,
    DROP COLUMN IF EXISTS change_kind, DROP COLUMN IF EXISTS task;
ALTER TABLE documents_threads ALTER COLUMN document SET NOT NULL;
-- +goose StatementEnd
