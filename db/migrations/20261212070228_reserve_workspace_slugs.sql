-- +goose Up
-- The instance admin UI lives at admin.<domain>, and other hosts of the
-- domain are kept for the instance: no workspace may take their slug
-- (workspaces.ReservedSlugs). A workspace already holding one stops this
-- migration: rename it first.
ALTER TABLE workspaces ADD CONSTRAINT workspaces_slug_not_reserved CHECK (slug NOT IN ('admin', 'api', 'www'));

-- +goose Down
ALTER TABLE workspaces DROP CONSTRAINT IF EXISTS workspaces_slug_not_reserved;
