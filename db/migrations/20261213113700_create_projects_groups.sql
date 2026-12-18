-- +goose Up
-- +goose StatementBegin

-- Project groups: a workspace's projects can be grouped, a project in one
-- group at most. A group has its own members and admins, which each of its
-- projects inherits on top of its own (see the projects_members view).
-- See internal/pkg/projects/README.md.
CREATE TABLE IF NOT EXISTS projects_groups
(
    id          UUID          NOT NULL DEFAULT uuidv7(),
    workspace   UUID          NOT NULL,
    name        VARCHAR(128)  NOT NULL,
    slug        TEXT          NOT NULL,
    description VARCHAR(1024) NULL,
    lucide_icon VARCHAR(128)  NULL,
    private     BOOLEAN       NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

ALTER TABLE projects_groups ADD CONSTRAINT projects_groups_pk PRIMARY KEY (id);
ALTER TABLE projects_groups
    ADD CONSTRAINT projects_groups_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
-- Target of the projects' (project_group, workspace) foreign key, so that a
-- project's group is always of its workspace.
ALTER TABLE projects_groups ADD CONSTRAINT projects_groups_id_workspace_unique UNIQUE (id, workspace);
CREATE UNIQUE INDEX IF NOT EXISTS projects_groups_workspace_name_unique ON projects_groups(workspace, LOWER(name));
CREATE UNIQUE INDEX IF NOT EXISTS projects_groups_workspace_slug_unique ON projects_groups(workspace, slug);

-- A group's own members, as users_projects for a project.
CREATE TABLE IF NOT EXISTS projects_groups_members
(
    "group"  UUID        NOT NULL,
    "user"   UUID        NOT NULL,
    added_on TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    is_admin BOOLEAN     NOT NULL DEFAULT FALSE
);

ALTER TABLE projects_groups_members ADD CONSTRAINT projects_groups_members_pk PRIMARY KEY ("group", "user");
ALTER TABLE projects_groups_members
    ADD CONSTRAINT projects_groups_members_group_fk
        FOREIGN KEY ("group") REFERENCES projects_groups(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE projects_groups_members
    ADD CONSTRAINT projects_groups_members_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS projects_groups_members_user_idx ON projects_groups_members("user");

ALTER TABLE projects ADD COLUMN IF NOT EXISTS project_group UUID NULL;
-- Deleting a group moves its projects out first; the foreign key only keeps
-- a project from pointing at a deleted group.
ALTER TABLE projects
    ADD CONSTRAINT projects_project_group_fk
        FOREIGN KEY (project_group, workspace) REFERENCES projects_groups(id, workspace)
            ON UPDATE CASCADE ON DELETE SET NULL (project_group);
CREATE INDEX IF NOT EXISTS projects_project_group_idx ON projects(project_group) WHERE project_group IS NOT NULL;

-- The effective members of each project: its own (users_projects) and those
-- of its group, admin when admin in either. Where each right comes from:
-- direct and direct_admin through the project itself, group_member and
-- group_admin through its group (a member can have both).
CREATE OR REPLACE VIEW projects_members AS
SELECT
    m.project,
    m."user",
    BOOL_OR(m.is_admin) AS is_admin,
    MIN(m.added_on)::TIMESTAMPTZ AS added_on,
    BOOL_OR(m.direct) AS direct,
    BOOL_OR(m.direct AND m.is_admin) AS direct_admin,
    BOOL_OR(NOT m.direct) AS group_member,
    BOOL_OR(NOT m.direct AND m.is_admin) AS group_admin
FROM (
    SELECT up.project, up."user", up.is_admin, up.added_on, TRUE AS direct
    FROM users_projects up
    UNION ALL
    SELECT p.id, gm."user", gm.is_admin, gm.added_on, FALSE
    FROM projects p
    JOIN projects_groups_members gm ON gm."group" = p.project_group
) m
GROUP BY m.project, m."user";

ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'project_group';

-- Activities of a project's moves between groups: `subject_id` is the
-- group it joined (or left, when it joined none), `details` gives both.
ALTER TYPE project_activity_subject ADD VALUE IF NOT EXISTS 'project_group';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP VIEW IF EXISTS projects_members;
DROP INDEX IF EXISTS projects_project_group_idx;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_project_group_fk;
ALTER TABLE projects DROP COLUMN IF EXISTS project_group;
DROP TABLE IF EXISTS projects_groups_members;
DROP TABLE IF EXISTS projects_groups;

DELETE FROM projects_activities WHERE subject = 'project_group';

ALTER TYPE project_activity_subject RENAME TO project_activity_subject_old;

CREATE TYPE project_activity_subject AS ENUM (
    'task',
    'sub_task',
    'milestone',
    'member',
    'admin',
    'document',
    'sprint',
    'label'
);

ALTER TABLE projects_activities
    ALTER COLUMN subject TYPE project_activity_subject
    USING subject::TEXT::project_activity_subject;

DROP TYPE project_activity_subject_old;

DELETE FROM admin_logs WHERE subject_type IN ('project_group');

ALTER TYPE admin_log_subject_type RENAME TO admin_log_subject_type_old;

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat',
    'workspace_members',
    'project',
    'workspace_group',
    'integration',
    'workspace_domain',
    'workspace_sso_connection'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;

-- +goose StatementEnd
