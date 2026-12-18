-- +goose Up
-- +goose StatementBegin

-- A member's data waiting to be erased from a workspace (GDPR erasure):
-- the membership is closed when the row is written, the erasure job then
-- deletes or anonymizes the rest and deletes the row last.
CREATE TABLE IF NOT EXISTS workspaces_erasures
(
    workspace    UUID        NOT NULL,
    "user"       UUID        NOT NULL,
    requested_by UUID        NULL,
    requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE workspaces_erasures ADD CONSTRAINT workspaces_erasures_pk PRIMARY KEY (workspace, "user");
ALTER TABLE workspaces_erasures ADD CONSTRAINT workspaces_erasures_workspace_fk
    FOREIGN KEY (workspace) REFERENCES workspaces (id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE workspaces_erasures ADD CONSTRAINT workspaces_erasures_user_fk
    FOREIGN KEY ("user") REFERENCES users (id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE workspaces_erasures ADD CONSTRAINT workspaces_erasures_requested_by_fk
    FOREIGN KEY (requested_by) REFERENCES users (id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS workspaces_erasures_requested_at_index ON workspaces_erasures (requested_at);

-- An erased member's project activity stays, without its author.
ALTER TABLE projects_activities ALTER COLUMN "user" DROP NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM projects_activities WHERE "user" IS NULL;
ALTER TABLE projects_activities ALTER COLUMN "user" SET NOT NULL;
DROP TABLE IF EXISTS workspaces_erasures;

-- +goose StatementEnd
