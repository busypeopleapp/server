-- +goose Up
-- +goose StatementBegin
ALTER TYPE admin_log_subject_type ADD VALUE 'workspace_members';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM admin_logs WHERE subject_type = 'workspace_members';

ALTER TYPE admin_log_subject_type RENAME TO admin_log_subject_type_old;

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;
-- +goose StatementEnd
