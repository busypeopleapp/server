-- +goose Up
-- +goose StatementBegin
-- Activities about a project's sprints (closing a sprint). `subject_id`
-- is the project, `details` the sprint number.
ALTER TYPE project_activity_subject ADD VALUE IF NOT EXISTS 'sprint';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM projects_activities WHERE subject IN ('sprint');

ALTER TYPE project_activity_subject RENAME TO project_activity_subject_old;

CREATE TYPE project_activity_subject AS ENUM (
    'task',
    'sub_task',
    'milestone',
    'member',
    'admin',
    'document'
);

ALTER TABLE projects_activities
    ALTER COLUMN subject TYPE project_activity_subject
    USING subject::TEXT::project_activity_subject;

DROP TYPE project_activity_subject_old;
-- +goose StatementEnd
