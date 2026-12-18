-- +goose Up
-- +goose StatementBegin

-- The archives of a member's data in a workspace (GDPR access and
-- portability): a background job builds each one into the storage, its
-- requester downloads it until it expires. The row outlives the workspace
-- (its name and slug are copied) and the member's erasure, so the archive
-- stays until it expires.
CREATE TYPE export_status AS ENUM ('pending', 'ready', 'failed');

CREATE TABLE IF NOT EXISTS workspaces_exports
(
    id             UUID          NOT NULL DEFAULT uuidv7(),
    workspace      UUID          NULL,
    workspace_name TEXT          NOT NULL,
    workspace_slug TEXT          NOT NULL,
    "user"         UUID          NOT NULL,
    requested_by   UUID          NOT NULL,
    status         export_status NOT NULL DEFAULT 'pending',
    attempts       SMALLINT      NOT NULL DEFAULT 0,
    "storage"      UUID          NULL,
    "path"         TEXT          NULL,
    size_bytes     BIGINT        NULL,
    requested_at   TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    ready_at       TIMESTAMPTZ   NULL,
    expires_at     TIMESTAMPTZ   NULL
);

ALTER TABLE workspaces_exports ADD CONSTRAINT workspaces_exports_pk PRIMARY KEY (id);
ALTER TABLE workspaces_exports ADD CONSTRAINT workspaces_exports_workspace_fk
    FOREIGN KEY (workspace) REFERENCES workspaces (id) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE workspaces_exports ADD CONSTRAINT workspaces_exports_user_fk
    FOREIGN KEY ("user") REFERENCES users (id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE workspaces_exports ADD CONSTRAINT workspaces_exports_requested_by_fk
    FOREIGN KEY (requested_by) REFERENCES users (id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE workspaces_exports ADD CONSTRAINT workspaces_exports_storage_fk
    FOREIGN KEY ("storage") REFERENCES storages (id) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE workspaces_exports ADD CONSTRAINT workspaces_exports_ready_check
    CHECK (status <> 'ready' OR ("path" IS NOT NULL AND ready_at IS NOT NULL AND expires_at IS NOT NULL));
CREATE INDEX IF NOT EXISTS workspaces_exports_pending_index
    ON workspaces_exports (requested_at) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS workspaces_exports_requested_by_index ON workspaces_exports (requested_by, requested_at);
CREATE INDEX IF NOT EXISTS workspaces_exports_member_index ON workspaces_exports (workspace, "user", requested_at);
CREATE INDEX IF NOT EXISTS workspaces_exports_expires_at_index ON workspaces_exports (expires_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS workspaces_exports;
DROP TYPE IF EXISTS export_status;

-- +goose StatementEnd
