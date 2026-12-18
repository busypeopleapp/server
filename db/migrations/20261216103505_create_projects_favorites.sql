-- +goose Up
-- +goose StatementBegin
-- Members' favorite projects (internal/pkg/projects). Membership is the
-- projects_members view, which no foreign key can reference: the favorite of
-- a project the user lost stays, and is ignored.
CREATE TABLE IF NOT EXISTS projects_favorites
(
    "user"     UUID        NOT NULL,
    project    UUID        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE projects_favorites ADD CONSTRAINT projects_favorites_pk PRIMARY KEY ("user", project);
ALTER TABLE projects_favorites
    ADD CONSTRAINT projects_favorites_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE projects_favorites
    ADD CONSTRAINT projects_favorites_project_fk
        FOREIGN KEY (project) REFERENCES projects(id) ON UPDATE CASCADE ON DELETE CASCADE;
-- Archiving a project deletes its favorites.
CREATE INDEX IF NOT EXISTS projects_favorites_project_index ON projects_favorites(project);

-- The latest activity of each project, read on each list of a user's projects.
CREATE INDEX IF NOT EXISTS projects_activities_project_created_index
    ON projects_activities(project, created_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS projects_activities_project_created_index;
DROP TABLE IF EXISTS projects_favorites;
-- +goose StatementEnd
