-- +goose Up
-- +goose StatementBegin
CREATE TYPE admin_log_action AS ENUM (
    'create',
    'read',
    'update',
    'delete'
);

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat'
);

CREATE TABLE admin_logs
(
    id             UUID                        NOT NULL DEFAULT uuidv7(),
    admin          UUID                        NULL,
    created_at     TIMESTAMPTZ                 NOT NULL DEFAULT NOW(),
    "action"       admin_log_action            NOT NULL,
    subject_type   admin_log_subject_type      NOT NULL,
    subject_id     TEXT                        NOT NULL,
    metadata       JSONB                       NOT NULL DEFAULT '{}'::JSONB,
    request_id     UUID                        NULL,
    ip_address     INET                        NULL
);

ALTER TABLE admin_logs ADD CONSTRAINT admin_logs_pk PRIMARY KEY (id);
ALTER TABLE admin_logs ADD CONSTRAINT admin_logs_admin_fk
    FOREIGN KEY (admin) REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS admin_logs_subject_idx ON admin_logs(subject_type, subject_id);
CREATE INDEX IF NOT EXISTS admin_logs_admin_idx ON admin_logs(admin) WHERE admin IS NOT NULL;
CREATE INDEX IF NOT EXISTS admin_logs_created_at_idx ON admin_logs(created_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS admin_logs;
DROP TYPE IF EXISTS admin_log_subject_type;
DROP TYPE IF EXISTS admin_log_action;
-- +goose StatementEnd
