-- +goose Up
-- +goose StatementBegin

-- Groups of members a workspace's admins manage, to grant access to
-- documents (and later to mention them, or share with them) at once.
CREATE TABLE IF NOT EXISTS workspaces_groups
(
    id          UUID          NOT NULL DEFAULT uuidv7(),
    workspace   UUID          NOT NULL,
    name        VARCHAR(128)  NOT NULL,
    description VARCHAR(1024) NULL,
    created_by  UUID          NULL,
    created_at  TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

ALTER TABLE workspaces_groups ADD CONSTRAINT workspaces_groups_pk PRIMARY KEY (id);

ALTER TABLE workspaces_groups
    ADD CONSTRAINT workspaces_groups_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE workspaces_groups
    ADD CONSTRAINT workspaces_groups_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- Names are unique in a workspace, whatever their case.
CREATE UNIQUE INDEX IF NOT EXISTS workspaces_groups_name_unique
    ON workspaces_groups(workspace, LOWER(name));

CREATE TABLE IF NOT EXISTS workspaces_groups_members
(
    "group"  UUID        NOT NULL,
    "user"   UUID        NOT NULL,
    added_on TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE workspaces_groups_members
    ADD CONSTRAINT workspaces_groups_members_pk PRIMARY KEY ("group", "user");

ALTER TABLE workspaces_groups_members
    ADD CONSTRAINT workspaces_groups_members_group_fk
        FOREIGN KEY ("group") REFERENCES workspaces_groups(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE workspaces_groups_members
    ADD CONSTRAINT workspaces_groups_members_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- The groups of a user, to resolve their access.
CREATE INDEX IF NOT EXISTS workspaces_groups_members_user_index
    ON workspaces_groups_members("user");

ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'workspace_group';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS workspaces_groups_members;
DROP TABLE IF EXISTS workspaces_groups;

DELETE FROM admin_logs WHERE subject_type IN ('workspace_group');

ALTER TYPE admin_log_subject_type RENAME TO admin_log_subject_type_old;

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat',
    'workspace_members',
    'project'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;

-- +goose StatementEnd
