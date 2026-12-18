-- +goose Up
-- +goose StatementBegin
ALTER TYPE project_activity_subject ADD VALUE IF NOT EXISTS 'document';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM projects_activities WHERE subject IN ('document');

ALTER TYPE project_activity_subject RENAME TO project_activity_subject_old;

CREATE TYPE project_activity_subject AS ENUM (
    'task',
    'sub_task',
    'milestone',
    'member',
    'admin'
);

ALTER TABLE projects_activities
    ALTER COLUMN subject TYPE project_activity_subject
    USING subject::TEXT::project_activity_subject;

DROP TYPE project_activity_subject_old;
-- +goose StatementEnd
