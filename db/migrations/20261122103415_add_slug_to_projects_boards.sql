-- +goose Up
-- +goose StatementBegin

-- URL-friendly identifier of a board, unique among the boards of its
-- project. The application generates it from the name on creation
-- (with a -2, -3, ... suffix on collision) and lets the author or an admin
-- change it later.
ALTER TABLE projects_boards ADD COLUMN slug TEXT NULL;

-- Backfill existing boards: lowercase ASCII words of the name joined by
-- hyphens ("board" when nothing is left), suffixed with -2, -3, ... when
-- several boards of a project end up with the same base.
UPDATE projects_boards b
SET slug = CASE WHEN named.rn = 1 THEN named.base ELSE named.base || '-' || named.rn END
FROM (
    SELECT id,
           base,
           ROW_NUMBER() OVER (PARTITION BY project, base ORDER BY id) AS rn
    FROM (
        SELECT id,
               project,
               COALESCE(
                   NULLIF(TRIM(BOTH '-' FROM REGEXP_REPLACE(LOWER(name), '[^a-z0-9]+', '-', 'g')), ''),
                   'board'
               ) AS base
        FROM projects_boards
    ) AS bases
) AS named
WHERE b.id = named.id;

ALTER TABLE projects_boards ALTER COLUMN slug SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS projects_boards_project_slug_unique ON projects_boards(project, slug);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS projects_boards_project_slug_unique;
ALTER TABLE projects_boards DROP COLUMN IF EXISTS slug;
-- +goose StatementEnd
