-- +goose Up
-- +goose StatementBegin

-- Per-workspace settings, changed by workspace admins. Only values that
-- differ from their default are stored; keys and types are registered in
-- code (see internal/pkg/workspacesettings).
CREATE TABLE IF NOT EXISTS workspaces_settings
(
    workspace  UUID        NOT NULL,
    "key"      TEXT        NOT NULL,
    "value"    TEXT        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID        NULL
);

ALTER TABLE workspaces_settings
    ADD CONSTRAINT workspaces_settings_pk PRIMARY KEY (workspace, "key");

ALTER TABLE workspaces_settings
    ADD CONSTRAINT workspaces_settings_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE workspaces_settings
    ADD CONSTRAINT workspaces_settings_updated_by_fk
        FOREIGN KEY (updated_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS workspaces_settings;
-- +goose StatementEnd
