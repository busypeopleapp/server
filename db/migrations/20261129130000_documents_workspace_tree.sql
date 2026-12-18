-- +goose Up
-- +goose StatementBegin

-- Documents belong to their workspace and live in a tree of folders. A
-- page has a home folder (NULL: the root) and can be linked into other
-- folders; it can be linked to projects and tasks. Task and milestone
-- descriptions keep their project, out of the tree.

CREATE TYPE document_profile AS ENUM ('page', 'task_description', 'milestone_description', 'comment');

ALTER TABLE documents ADD COLUMN workspace UUID NULL;
UPDATE documents d SET workspace = p.workspace FROM projects p WHERE p.id = d.project;
ALTER TABLE documents ALTER COLUMN workspace SET NOT NULL;
ALTER TABLE documents
    ADD CONSTRAINT documents_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE documents ADD COLUMN profile document_profile NOT NULL DEFAULT 'page';
UPDATE documents SET profile = 'task_description'
    WHERE id IN (SELECT description_document FROM tasks WHERE description_document IS NOT NULL);
UPDATE documents SET profile = 'milestone_description'
    WHERE id IN (SELECT description_document FROM projects_milestones WHERE description_document IS NOT NULL);
-- Internal documents describing nothing are kept as comments.
UPDATE documents SET profile = 'comment' WHERE internal IS TRUE AND profile = 'page';

ALTER TABLE documents ADD COLUMN folder UUID NULL;
ALTER TABLE documents ADD COLUMN "rank" TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN restricted BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE documents ADD COLUMN trashed_at TIMESTAMPTZ NULL;
ALTER TABLE documents ADD COLUMN trashed_by UUID NULL;
ALTER TABLE documents
    ADD CONSTRAINT documents_trashed_by_fk
        FOREIGN KEY (trashed_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

CREATE TYPE documents_folder_system AS ENUM ('projects', 'project');

CREATE TABLE IF NOT EXISTS documents_folders
(
    id          UUID                    NOT NULL DEFAULT uuidv7(),
    workspace   UUID                    NOT NULL,
    parent      UUID                    NULL,
    name        VARCHAR(256)            NOT NULL,
    "rank"      TEXT                    NOT NULL,
    restricted  BOOLEAN                 NOT NULL DEFAULT FALSE,
    -- System folders: `projects` holds one `project` folder per project.
    -- They cannot be renamed, moved or trashed by users. `project` is not
    -- a foreign key: once the project is deleted, its folder is still
    -- found to trash the documents homed in it.
    system      documents_folder_system NULL,
    project     UUID                    NULL,
    created_by  UUID                    NULL,
    created_at  TIMESTAMPTZ             NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ             NOT NULL DEFAULT NOW(),
    trashed_at  TIMESTAMPTZ             NULL,
    trashed_by  UUID                    NULL
);

ALTER TABLE documents_folders ADD CONSTRAINT documents_folders_pk PRIMARY KEY (id);
ALTER TABLE documents_folders
    ADD CONSTRAINT documents_folders_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_folders
    ADD CONSTRAINT documents_folders_parent_fk
        FOREIGN KEY (parent) REFERENCES documents_folders(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_folders
    ADD CONSTRAINT documents_folders_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE documents_folders
    ADD CONSTRAINT documents_folders_trashed_by_fk
        FOREIGN KEY (trashed_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE documents_folders
    ADD CONSTRAINT documents_folders_project_check CHECK ((system = 'project') = (project IS NOT NULL));

-- Folder names are unique among their siblings, whatever their case
-- (trashed folders aside).
CREATE UNIQUE INDEX IF NOT EXISTS documents_folders_name_unique
    ON documents_folders(workspace, COALESCE(parent, '00000000-0000-0000-0000-000000000000'::UUID), LOWER(name))
    WHERE trashed_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS documents_folders_projects_unique
    ON documents_folders(workspace) WHERE system = 'projects';
CREATE UNIQUE INDEX IF NOT EXISTS documents_folders_project_unique
    ON documents_folders(project) WHERE system = 'project';
CREATE INDEX IF NOT EXISTS documents_folders_parent_index ON documents_folders(parent);

ALTER TABLE documents
    ADD CONSTRAINT documents_folder_fk
        FOREIGN KEY (folder) REFERENCES documents_folders(id)
            ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_workspace_folder_index ON documents(workspace, folder);

-- A page linked into another folder than its home, like a symbolic link.
CREATE TABLE IF NOT EXISTS documents_folder_links
(
    document   UUID        NOT NULL,
    folder     UUID        NOT NULL,
    "rank"     TEXT        NOT NULL,
    created_by UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE documents_folder_links ADD CONSTRAINT documents_folder_links_pk PRIMARY KEY (document, folder);
ALTER TABLE documents_folder_links
    ADD CONSTRAINT documents_folder_links_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_folder_links
    ADD CONSTRAINT documents_folder_links_folder_fk
        FOREIGN KEY (folder) REFERENCES documents_folders(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_folder_links
    ADD CONSTRAINT documents_folder_links_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_folder_links_folder_index ON documents_folder_links(folder);

-- Projects and tasks a page is linked to.
CREATE TABLE IF NOT EXISTS documents_projects
(
    document   UUID        NOT NULL,
    project    UUID        NOT NULL,
    created_by UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE documents_projects ADD CONSTRAINT documents_projects_pk PRIMARY KEY (document, project);
ALTER TABLE documents_projects
    ADD CONSTRAINT documents_projects_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_projects
    ADD CONSTRAINT documents_projects_project_fk
        FOREIGN KEY (project) REFERENCES projects(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_projects
    ADD CONSTRAINT documents_projects_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_projects_project_index ON documents_projects(project);

CREATE TABLE IF NOT EXISTS documents_tasks
(
    document   UUID        NOT NULL,
    task       UUID        NOT NULL,
    created_by UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE documents_tasks ADD CONSTRAINT documents_tasks_pk PRIMARY KEY (document, task);
ALTER TABLE documents_tasks
    ADD CONSTRAINT documents_tasks_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_tasks
    ADD CONSTRAINT documents_tasks_task_fk
        FOREIGN KEY (task) REFERENCES tasks(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_tasks
    ADD CONSTRAINT documents_tasks_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_tasks_task_index ON documents_tasks(task);

-- Owners of a page: full rights on it.
CREATE TABLE IF NOT EXISTS documents_owners
(
    document UUID        NOT NULL,
    "user"   UUID        NOT NULL,
    added_on TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE documents_owners ADD CONSTRAINT documents_owners_pk PRIMARY KEY (document, "user");
ALTER TABLE documents_owners
    ADD CONSTRAINT documents_owners_document_fk
        FOREIGN KEY (document) REFERENCES documents(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_owners
    ADD CONSTRAINT documents_owners_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS documents_owners_user_index ON documents_owners("user");

-- The /projects folder of every workspace, and a folder per project.
INSERT INTO documents_folders (workspace, name, "rank", system)
SELECT id, 'projects', 'V', 'projects' FROM workspaces;

INSERT INTO documents_folders (workspace, parent, name, "rank", system, project)
SELECT p.workspace, root.id, p.name,
       LPAD(ROW_NUMBER() OVER (PARTITION BY p.workspace ORDER BY LOWER(p.name), p.id)::TEXT, 8, '0') || 'V',
       'project', p.id
FROM projects p
JOIN documents_folders root ON root.workspace = p.workspace AND root.system = 'projects';

-- Pages go to their project's folder and stay linked to it; their
-- creators own them.
UPDATE documents d SET
    folder = f.id,
    "rank" = r.rnk
FROM documents_folders f, (
    SELECT id, LPAD(ROW_NUMBER() OVER (PARTITION BY project ORDER BY LOWER(name), id)::TEXT, 8, '0') || 'V' AS rnk
    FROM documents WHERE profile = 'page'
) r
WHERE d.profile = 'page' AND f.system = 'project' AND f.project = d.project AND r.id = d.id;

INSERT INTO documents_projects (document, project, created_by)
SELECT id, project, created_by FROM documents WHERE profile = 'page';

INSERT INTO documents_owners (document, "user")
SELECT id, created_by FROM documents WHERE profile = 'page' AND created_by IS NOT NULL;

-- Only descriptions (and comments) keep a project: deleting it deletes them.
UPDATE documents SET project = NULL WHERE profile = 'page';
ALTER TABLE documents ALTER COLUMN project DROP NOT NULL;
ALTER TABLE documents
    ADD CONSTRAINT documents_project_check CHECK ((profile = 'page') = (project IS NULL));
ALTER TABLE documents DROP COLUMN internal;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE documents ADD COLUMN internal BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE documents SET internal = TRUE WHERE profile <> 'page';
ALTER TABLE documents DROP CONSTRAINT IF EXISTS documents_project_check;
UPDATE documents d SET project = (
    SELECT dp.project FROM documents_projects dp WHERE dp.document = d.id ORDER BY dp.created_at LIMIT 1
) WHERE d.project IS NULL;
DELETE FROM documents WHERE project IS NULL;
ALTER TABLE documents ALTER COLUMN project SET NOT NULL;

DROP TABLE IF EXISTS documents_owners;
DROP TABLE IF EXISTS documents_tasks;
DROP TABLE IF EXISTS documents_projects;
DROP TABLE IF EXISTS documents_folder_links;
ALTER TABLE documents DROP CONSTRAINT IF EXISTS documents_folder_fk;
DROP TABLE IF EXISTS documents_folders;
DROP TYPE IF EXISTS documents_folder_system;

DROP INDEX IF EXISTS documents_workspace_folder_index;
ALTER TABLE documents DROP COLUMN IF EXISTS trashed_by;
ALTER TABLE documents DROP COLUMN IF EXISTS trashed_at;
ALTER TABLE documents DROP COLUMN IF EXISTS restricted;
ALTER TABLE documents DROP COLUMN IF EXISTS "rank";
ALTER TABLE documents DROP COLUMN IF EXISTS folder;
ALTER TABLE documents DROP COLUMN IF EXISTS profile;
ALTER TABLE documents DROP COLUMN IF EXISTS workspace;
DROP TYPE IF EXISTS document_profile;

-- +goose StatementEnd
