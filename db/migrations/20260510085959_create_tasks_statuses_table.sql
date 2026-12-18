-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS tasks_statuses
(
    id              UUID          NOT NULL DEFAULT uuidv7(),
    project         UUID          NOT NULL,
    name            TEXT          NOT NULL,
    after_statuses  UUID[]        NULL,
    from_todo       BOOLEAN       NOT NULL DEFAULT FALSE,
    color           TEXT          NULL,
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

ALTER TABLE tasks_statuses ADD CONSTRAINT tasks_statuses_pk PRIMARY KEY (id);

-- Statuses are project-scoped: each project carries its own ordered
-- list. Cascade so dropping a project drops its status definitions —
-- task rows independently lose their status FK via SET NULL (see the
-- tasks table migration).
ALTER TABLE tasks_statuses
    ADD CONSTRAINT tasks_statuses_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- Names must be unique within a project — the UI relies on a status
-- name to identify a column without further disambiguation, and a
-- duplicate would render two indistinguishable lanes.
CREATE UNIQUE INDEX IF NOT EXISTS tasks_statuses_project_name_unique
    ON tasks_statuses(project, name);

-- Listing statuses of a project is always sorted by id.
CREATE INDEX IF NOT EXISTS tasks_statuses_project_index
    ON tasks_statuses(project, id ASC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS tasks_statuses;
-- +goose StatementEnd
