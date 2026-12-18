-- +goose Up
-- +goose StatementBegin

-- Quotas become plans (internal/pkg/plans/README.md): a plan has limits
-- (users, storage, messages...) and, later, features. Data is kept.
ALTER TABLE quotas RENAME TO plans;
ALTER TABLE plans RENAME CONSTRAINT quotas_pk TO plans_pk;
ALTER TABLE plans RENAME CONSTRAINT quotas_name_unique TO plans_name_unique;
ALTER TABLE plans RENAME CONSTRAINT quotas_users_check TO plans_users_check;
ALTER TABLE plans RENAME CONSTRAINT quotas_storage_check TO plans_storage_check;
ALTER TABLE plans RENAME CONSTRAINT quotas_messages_check TO plans_messages_check;
ALTER TABLE plans RENAME CONSTRAINT quotas_projects_check TO plans_projects_check;
ALTER TABLE plans RENAME CONSTRAINT quotas_documents_check TO plans_documents_check;
ALTER TABLE plans RENAME CONSTRAINT quotas_call_participants_check TO plans_call_participants_check;
ALTER TABLE plans RENAME CONSTRAINT quotas_call_hours_check TO plans_call_hours_check;

ALTER TABLE workspaces_quotas RENAME TO workspaces_plans;
ALTER TABLE workspaces_plans RENAME COLUMN quota TO plan;
ALTER TABLE workspaces_plans RENAME CONSTRAINT workspaces_quotas_pk TO workspaces_plans_pk;
ALTER TABLE workspaces_plans RENAME CONSTRAINT workspaces_quotas_quota_fk TO workspaces_plans_plan_fk;
ALTER TABLE workspaces_plans RENAME CONSTRAINT workspaces_quotas_workspace_fk TO workspaces_plans_workspace_fk;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE workspaces_plans RENAME CONSTRAINT workspaces_plans_workspace_fk TO workspaces_quotas_workspace_fk;
ALTER TABLE workspaces_plans RENAME CONSTRAINT workspaces_plans_plan_fk TO workspaces_quotas_quota_fk;
ALTER TABLE workspaces_plans RENAME CONSTRAINT workspaces_plans_pk TO workspaces_quotas_pk;
ALTER TABLE workspaces_plans RENAME COLUMN plan TO quota;
ALTER TABLE workspaces_plans RENAME TO workspaces_quotas;

ALTER TABLE plans RENAME CONSTRAINT plans_call_hours_check TO quotas_call_hours_check;
ALTER TABLE plans RENAME CONSTRAINT plans_call_participants_check TO quotas_call_participants_check;
ALTER TABLE plans RENAME CONSTRAINT plans_documents_check TO quotas_documents_check;
ALTER TABLE plans RENAME CONSTRAINT plans_projects_check TO quotas_projects_check;
ALTER TABLE plans RENAME CONSTRAINT plans_messages_check TO quotas_messages_check;
ALTER TABLE plans RENAME CONSTRAINT plans_storage_check TO quotas_storage_check;
ALTER TABLE plans RENAME CONSTRAINT plans_users_check TO quotas_users_check;
ALTER TABLE plans RENAME CONSTRAINT plans_name_unique TO quotas_name_unique;
ALTER TABLE plans RENAME CONSTRAINT plans_pk TO quotas_pk;
ALTER TABLE plans RENAME TO quotas;
-- +goose StatementEnd
