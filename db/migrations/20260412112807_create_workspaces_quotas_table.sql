-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS workspaces_quotas
(
    workspace              UUID                NOT NULL,
    quota                  UUID                NULL,
    set_on                 TIMESTAMPTZ         NOT NULL DEFAULT NOW()
);

ALTER TABLE workspaces_quotas
    ADD CONSTRAINT workspaces_quotas_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE workspaces_quotas
    ADD CONSTRAINT workspaces_quotas_quota_fk
        FOREIGN KEY (quota) REFERENCES quotas(id)
            ON UPDATE CASCADE ON DELETE RESTRICT;

ALTER TABLE workspaces_quotas ADD CONSTRAINT workspaces_quotas_pk PRIMARY KEY (workspace);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS workspaces_quotas;
-- +goose StatementEnd
