-- +goose Up
-- +goose StatementBegin
-- Access to folders and pages: entries giving a principal a level. A
-- folder or page inherits the entries of its parent folder (a page: of its
-- home folder), unless it is restricted. Workspace admins and the owners
-- of a page manage it whatever the entries say.
CREATE TYPE documents_principal AS ENUM (
    'user',
    'group',
    'project_members',
    'project_admins',
    'chat_participants',
    'workspace_members',
    'workspace_admins'
);

-- Levels are ordered: each one includes those before it.
CREATE TYPE documents_access_level AS ENUM ('view', 'comment', 'edit', 'manage');

-- `direct` entries are set by users; `system` ones come with a project's
-- folder and cannot be removed; `project_link` ones come with a link to a
-- project and go with it.
CREATE TYPE documents_acl_source AS ENUM ('direct', 'system', 'project_link');

CREATE TABLE IF NOT EXISTS documents_acl
(
    id                UUID                   NOT NULL DEFAULT uuidv7(),
    workspace         UUID                   NOT NULL,
    document          UUID                   NULL,
    folder            UUID                   NULL,
    principal         documents_principal    NOT NULL,
    principal_user    UUID                   NULL,
    principal_group   UUID                   NULL,
    principal_project UUID                   NULL,
    principal_chat    UUID                   NULL,
    level             documents_access_level NOT NULL,
    source            documents_acl_source   NOT NULL DEFAULT 'direct',
    created_by        UUID                   NULL,
    created_at        TIMESTAMPTZ            NOT NULL DEFAULT NOW()
);

ALTER TABLE documents_acl ADD CONSTRAINT documents_acl_pk PRIMARY KEY (id);

ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_folder_fk
        FOREIGN KEY (folder) REFERENCES documents_folders(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_principal_user_fk
        FOREIGN KEY (principal_user) REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_principal_group_fk
        FOREIGN KEY (principal_group) REFERENCES workspaces_groups(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_principal_project_fk
        FOREIGN KEY (principal_project) REFERENCES projects(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_principal_chat_fk
        FOREIGN KEY (workspace, principal_chat) REFERENCES chats(workspace, id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;

-- An entry is on a page or a folder.
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_target_check CHECK ((document IS NULL) <> (folder IS NULL));
-- The principal's id matches its kind.
ALTER TABLE documents_acl
    ADD CONSTRAINT documents_acl_principal_check CHECK (
        (principal_user IS NOT NULL) = (principal = 'user')
        AND (principal_group IS NOT NULL) = (principal = 'group')
        AND (principal_project IS NOT NULL) = (principal IN ('project_members', 'project_admins'))
        AND (principal_chat IS NOT NULL) = (principal = 'chat_participants')
    );

CREATE UNIQUE INDEX IF NOT EXISTS documents_acl_unique
    ON documents_acl(document, folder, principal, principal_user, principal_group, principal_project, principal_chat, source)
    NULLS NOT DISTINCT;
CREATE INDEX IF NOT EXISTS documents_acl_document_index ON documents_acl(document) WHERE document IS NOT NULL;
CREATE INDEX IF NOT EXISTS documents_acl_folder_index ON documents_acl(folder) WHERE folder IS NOT NULL;
CREATE INDEX IF NOT EXISTS documents_acl_workspace_folders_index ON documents_acl(workspace) WHERE folder IS NOT NULL;

-- System folders: `/projects` is shown to the members of any project
-- (computed), and a project's folder only to its project.
UPDATE documents_folders SET restricted = TRUE WHERE system IS NOT NULL;

INSERT INTO documents_acl (workspace, folder, principal, principal_project, level, source)
SELECT workspace, id, 'project_members'::documents_principal, project, 'edit'::documents_access_level,
       'system'::documents_acl_source
FROM documents_folders
WHERE system = 'project'
UNION ALL
SELECT workspace, id, 'project_admins'::documents_principal, project, 'manage'::documents_access_level,
       'system'::documents_acl_source
FROM documents_folders
WHERE system = 'project';

-- Folders and pages at the root: viewed by the workspace members, managed
-- by the folder's creator (a page's owners manage it anyway).
INSERT INTO documents_acl (workspace, folder, principal, level)
SELECT workspace, id, 'workspace_members', 'view'
FROM documents_folders
WHERE parent IS NULL AND system IS NULL;

INSERT INTO documents_acl (workspace, folder, principal, principal_user, level)
SELECT workspace, id, 'user', created_by, 'manage'
FROM documents_folders
WHERE system IS NULL AND created_by IS NOT NULL;

INSERT INTO documents_acl (workspace, document, principal, level)
SELECT workspace, id, 'workspace_members', 'view'
FROM documents
WHERE profile = 'page' AND folder IS NULL;

-- A page linked to a project is viewed by the project's members.
INSERT INTO documents_acl (workspace, document, principal, principal_project, level, source)
SELECT d.workspace, d.id, 'project_members', dp.project, 'view', 'project_link'
FROM documents_projects dp
JOIN documents d ON d.id = dp.document;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS documents_acl;
DROP TYPE IF EXISTS documents_acl_source;
DROP TYPE IF EXISTS documents_access_level;
DROP TYPE IF EXISTS documents_principal;
UPDATE documents_folders SET restricted = FALSE WHERE system IS NOT NULL;
-- +goose StatementEnd
