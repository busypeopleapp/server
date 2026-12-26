-- +goose Up
-- +goose StatementBegin

-- The folder of an integration, in `/integrations`. It outlives the
-- removal of the integration, whose row stays, and is found back when it is
-- added again.
ALTER TABLE documents_folders ADD COLUMN integration UUID NULL;
ALTER TABLE documents_folders
    ADD CONSTRAINT documents_folders_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE documents_folders
    ADD CONSTRAINT documents_folders_integration_check CHECK ((system = 'integration') = (integration IS NOT NULL));

CREATE UNIQUE INDEX IF NOT EXISTS documents_folders_integrations_unique
    ON documents_folders(workspace) WHERE system = 'integrations';
CREATE UNIQUE INDEX IF NOT EXISTS documents_folders_integration_unique
    ON documents_folders(integration) WHERE system = 'integration';

-- The integrations' folders take no name from anyone: a workspace may have
-- an "integrations" folder of its own already, and two integrations the
-- same name.
DROP INDEX IF EXISTS documents_folders_name_unique;
CREATE UNIQUE INDEX documents_folders_name_unique
    ON documents_folders(workspace, COALESCE(parent, '00000000-0000-0000-0000-000000000000'::UUID), LOWER(name))
    WHERE trashed_at IS NULL AND (system IS NULL OR system IN ('projects', 'project'));

-- The folders of the integrations in place that write pages: private, but
-- to their bot and the workspace admins. `/integrations` goes last at the
-- root: right after the highest rank there.
INSERT INTO documents_folders (workspace, name, "rank", restricted, system)
SELECT w.workspace, 'integrations',
       COALESCE((
           SELECT MAX(s.r COLLATE "C") FROM (
               SELECT f."rank" AS r FROM documents_folders f WHERE f.workspace = w.workspace AND f.parent IS NULL
               UNION ALL
               SELECT d."rank" FROM documents d
               WHERE d.workspace = w.workspace AND d.folder IS NULL AND d.profile = 'page'
           ) s
       ), '') || 'V', TRUE, 'integrations'
FROM (
    SELECT DISTINCT i.workspace FROM integrations i
    WHERE i.removed_at IS NULL AND i.manifest -> 'scopes' ? 'pages:write'
) w;

INSERT INTO documents_folders (workspace, parent, name, "rank", restricted, system, integration)
SELECT i.workspace, r.id, i.manifest ->> 'name',
       REPEAT('V', (ROW_NUMBER() OVER (PARTITION BY i.workspace ORDER BY i.added_at, i.id))::INTEGER),
       TRUE, 'integration', i.id
FROM integrations i
JOIN documents_folders r ON r.workspace = i.workspace AND r.system = 'integrations'
WHERE i.removed_at IS NULL AND i.manifest -> 'scopes' ? 'pages:write';

INSERT INTO documents_acl (workspace, folder, principal, principal_user, level, source)
SELECT f.workspace, f.id, 'user', i.bot, 'manage', 'system'
FROM documents_folders f
JOIN integrations i ON i.id = f.integration
WHERE f.system = 'integration';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- The pages of the integrations stay: their folder is set to NULL, which is
-- the root, where only their access entries and their owners show them.
DELETE FROM documents_folders WHERE system = 'integration';
DELETE FROM documents_folders WHERE system = 'integrations';

DROP INDEX IF EXISTS documents_folders_name_unique;
CREATE UNIQUE INDEX documents_folders_name_unique
    ON documents_folders(workspace, COALESCE(parent, '00000000-0000-0000-0000-000000000000'::UUID), LOWER(name))
    WHERE trashed_at IS NULL;

DROP INDEX IF EXISTS documents_folders_integration_unique;
DROP INDEX IF EXISTS documents_folders_integrations_unique;
ALTER TABLE documents_folders DROP CONSTRAINT IF EXISTS documents_folders_integration_check;
ALTER TABLE documents_folders DROP CONSTRAINT IF EXISTS documents_folders_integration_fk;
ALTER TABLE documents_folders DROP COLUMN IF EXISTS integration;

-- +goose StatementEnd
