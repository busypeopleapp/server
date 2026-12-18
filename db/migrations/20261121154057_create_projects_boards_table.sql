-- +goose Up
-- +goose StatementBegin

-- Custom kanban boards of a project. A board is a saved view over the
-- project's tasks: which status columns to show (in order) and which
-- tasks to include. It does not own tasks nor change their order.
--
-- `owner` is the user who created the board. It becomes NULL when the
-- owner leaves the project (private boards are deleted then, shared
-- ones are kept) or when the user account is deleted; an ownerless
-- board is managed by project / workspace admins.
--
-- `statuses` lists the active status columns in display order; empty
-- means every status of the project. Statuses are project-scoped and
-- validated in app code (PG cannot FK array elements); deleting a
-- status removes it from every board in the same transaction.
--
-- `assignees` restricts the board to tasks assigned to one of these
-- users; empty means no assignee filter.
CREATE TABLE IF NOT EXISTS projects_boards
(
    id                UUID         NOT NULL DEFAULT uuidv7(),
    project           UUID         NOT NULL,
    owner             UUID         NULL,
    name              TEXT         NOT NULL,
    shared            BOOLEAN      NOT NULL DEFAULT FALSE,
    statuses          UUID[]       NOT NULL DEFAULT '{}',
    assignees         UUID[]       NOT NULL DEFAULT '{}',
    include_archived  BOOLEAN      NOT NULL DEFAULT FALSE,
    include_completed BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

ALTER TABLE projects_boards ADD CONSTRAINT projects_boards_pk PRIMARY KEY (id);

ALTER TABLE projects_boards
    ADD CONSTRAINT projects_boards_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE projects_boards
    ADD CONSTRAINT projects_boards_owner_fk
        FOREIGN KEY (owner) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- "boards of project X owned by me" and the member-leaves cleanup.
CREATE INDEX IF NOT EXISTS projects_boards_project_owner_index ON projects_boards(project, owner);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS projects_boards;
-- +goose StatementEnd
