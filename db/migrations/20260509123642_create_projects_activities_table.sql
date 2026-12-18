-- +goose Up
-- +goose StatementBegin
CREATE TYPE project_activity_subject AS ENUM (
    'task',
    'sub_task',
    'milestone',
    'member',
    'admin'
);

CREATE TYPE project_activity_action AS ENUM (
    'create',
    'update',
    'archive',
    'comment',
    'complete',
    'delete'
);


CREATE TABLE IF NOT EXISTS projects_activities
(
    id                    UUID                       NOT NULL DEFAULT uuidv7(),
    "user"                UUID                       NOT NULL,
    project               UUID                       NOT NULL,
    subject               project_activity_subject   NOT NULL,
    subject_id            UUID                       NOT NULL,
    action                project_activity_action    NOT NULL,
    created_at            TIMESTAMPTZ                NOT NULL DEFAULT NOW()
);

ALTER TABLE projects_activities ADD CONSTRAINT projects_activities_pk PRIMARY KEY (id);

ALTER TABLE projects_activities
    ADD CONSTRAINT projects_activities_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE projects_activities
    ADD CONSTRAINT projects_activities_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS projects_activities_project_index ON projects_activities(project, id DESC);
CREATE INDEX IF NOT EXISTS projects_activities_subject_index ON projects_activities(subject, subject_id, id DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS projects_activities;
DROP TYPE IF EXISTS project_activity_action;
DROP TYPE IF EXISTS project_activity_subject;
-- +goose StatementEnd
