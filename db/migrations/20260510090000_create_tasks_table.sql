-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS tasks
(
    id             UUID         NOT NULL DEFAULT uuidv7(),
    project        UUID         NOT NULL,
    parent_task    UUID         NULL,
    name           TEXT         NOT NULL,
    description    TEXT         NOT NULL DEFAULT '',
    assignee       UUID         NULL,
    status         UUID         NULL,
    due_date       TIMESTAMPTZ  NULL,
    completed_at   TIMESTAMPTZ  NULL,
    archived_at    TIMESTAMPTZ  NULL,
    created_by     UUID         NULL,
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

ALTER TABLE tasks ADD CONSTRAINT tasks_pk PRIMARY KEY (id);

-- Cascade on project delete: dropping a project drops its tasks. The
-- per-task activity rows already cascade via projects_activities's
-- own FK on `project`.
ALTER TABLE tasks
    ADD CONSTRAINT tasks_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- Cascade on parent delete: deleting a task removes its sub-tasks.
-- Application code enforces a single nesting level (a sub-task may
-- not itself be a parent) and that the sub-task and parent share the
-- same project — neither constraint is expressible in plain DDL.
ALTER TABLE tasks
    ADD CONSTRAINT tasks_parent_task_fk
        FOREIGN KEY (parent_task) REFERENCES tasks(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- SET NULL on user delete: a task survives the disappearance of its
-- assignee or original creator — the row remains in the project audit
-- trail with a null reference rather than vanishing silently.
ALTER TABLE tasks
    ADD CONSTRAINT tasks_assignee_fk
        FOREIGN KEY (assignee) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE tasks
    ADD CONSTRAINT tasks_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE tasks
    ADD CONSTRAINT tasks_status_fk
        FOREIGN KEY (status) REFERENCES tasks_statuses(id)
            ON UPDATE CASCADE ON DELETE RESTRICT;

-- "list tasks of project X, newest first" — same covering-index shape
-- as projects_activities. PG reads B-trees backward so an ASC ordering
-- is also covered without a second index.
CREATE INDEX IF NOT EXISTS tasks_project_index     ON tasks(project, id DESC);
-- Partial indexes — most tasks are top-level / unassigned, so the
-- partial form keeps the index small and `IS NULL` lookups still hit
-- the seq scan branch (rare).
CREATE INDEX IF NOT EXISTS tasks_parent_task_index ON tasks(parent_task) WHERE parent_task IS NOT NULL;
CREATE INDEX IF NOT EXISTS tasks_assignee_index    ON tasks(assignee)    WHERE assignee    IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS tasks;
-- +goose StatementEnd
