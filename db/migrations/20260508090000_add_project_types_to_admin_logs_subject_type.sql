-- +goose Up
-- +goose StatementBegin
ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'project';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM admin_logs WHERE subject_type IN ('project');

ALTER TYPE admin_log_subject_type RENAME TO admin_log_subject_type_old;

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat',
    'workspace_members'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;
-- +goose StatementEnd
