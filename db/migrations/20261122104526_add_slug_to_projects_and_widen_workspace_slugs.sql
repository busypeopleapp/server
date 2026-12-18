-- +goose Up
-- +goose StatementBegin

-- Workspaces, projects and boards share one slug rule (pkg/slugs): up
-- to 128 characters.
ALTER TABLE workspaces ALTER COLUMN slug TYPE VARCHAR(128);

-- URL-friendly identifier of a project, unique among the projects of its
-- workspace. The application generates it from the name on creation
-- (with a -2, -3, ... suffix on collision) and lets project / workspace
-- admins change it later.
ALTER TABLE projects ADD COLUMN slug TEXT NULL;

-- Backfill existing projects the way pkg/slugs does: accents removed
-- (unaccent), lowercase, words of [a-z0-9] joined by single hyphens, at
-- most 120 characters (room for a suffix), "project" when nothing is
-- left; then -2, -3, ... for projects of a workspace with the same base.
UPDATE projects p
SET slug = CASE WHEN named.rn = 1 THEN named.base ELSE named.base || '-' || named.rn END
FROM (
    SELECT id,
           base,
           ROW_NUMBER() OVER (PARTITION BY workspace, base ORDER BY id) AS rn
    FROM (
        SELECT id,
               workspace,
               COALESCE(
                   NULLIF(
                       TRIM(BOTH '-' FROM LEFT(
                           TRIM(BOTH '-' FROM REGEXP_REPLACE(LOWER(unaccent(name)), '[^a-z0-9]+', '-', 'g')),
                           120
                       )),
                       ''
                   ),
                   'project'
               ) AS base
        FROM projects
    ) AS bases
) AS named
WHERE p.id = named.id;

ALTER TABLE projects ALTER COLUMN slug SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS projects_workspace_slug_unique ON projects(workspace, slug);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS projects_workspace_slug_unique;
ALTER TABLE projects DROP COLUMN IF EXISTS slug;
-- Fails if a workspace slug longer than 64 characters was stored since.
ALTER TABLE workspaces ALTER COLUMN slug TYPE VARCHAR(64);
-- +goose StatementEnd
