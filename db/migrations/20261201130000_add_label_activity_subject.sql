-- +goose Up
-- +goose StatementBegin
-- Activities about a project's label categories and values: `subject_id`
-- is the category or the value, `details` says which (`category`,
-- `value`).
ALTER TYPE project_activity_subject ADD VALUE IF NOT EXISTS 'label';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM projects_activities WHERE subject = 'label';

ALTER TYPE project_activity_subject RENAME TO project_activity_subject_old;

CREATE TYPE project_activity_subject AS ENUM (
    'task',
    'sub_task',
    'milestone',
    'member',
    'admin',
    'document',
    'sprint'
);

ALTER TABLE projects_activities
    ALTER COLUMN subject TYPE project_activity_subject
    USING subject::TEXT::project_activity_subject;

DROP TYPE project_activity_subject_old;
-- +goose StatementEnd
