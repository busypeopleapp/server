-- +goose Up
-- +goose StatementBegin

-- What a workspace's members may still do: `active` allows everything,
-- `read_only` allows reading (and keeping one's own reading state), and
-- `locked` allows only what its members need to leave with their data.
-- The entry points (REST, MCP, CalDAV and feeds, realtime, calls, OAuth)
-- enforce it; instance admins set it.
CREATE TYPE workspace_state AS ENUM ('active', 'read_only', 'locked');

ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS state workspace_state NOT NULL DEFAULT 'active';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE workspaces DROP COLUMN IF EXISTS state;
DROP TYPE IF EXISTS workspace_state;

-- +goose StatementEnd
