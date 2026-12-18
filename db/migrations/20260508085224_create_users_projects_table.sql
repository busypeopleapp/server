-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS users_projects
(
    "user"                 UUID                NOT NULL,
    project                UUID                NOT NULL,
    added_on               TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    is_admin               BOOLEAN             NOT NULL DEFAULT FALSE
);

ALTER TABLE users_projects
    ADD CONSTRAINT users_projects_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE users_projects
    ADD CONSTRAINT users_projects_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS users_projects_project_index ON users_projects(project);
CREATE UNIQUE INDEX IF NOT EXISTS users_projects_unique ON users_projects("user", project);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS users_projects;
-- +goose StatementEnd
