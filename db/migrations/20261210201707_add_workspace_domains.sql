-- +goose Up
-- +goose StatementBegin

-- Domains a workspace proves it owns with a DNS TXT record. A verified
-- domain lets the workspace's own identity providers sign in emails of that
-- domain. A domain is verified for at most one workspace (the partial unique
-- index); it is checked again daily: a failed check suspends it, and a
-- domain suspended for a week goes back to pending, freeing it. See
-- internal/pkg/domains/README.md.
CREATE TABLE IF NOT EXISTS workspace_domains
(
    id              UUID        NOT NULL DEFAULT uuidv7(),
    workspace       UUID        NOT NULL,
    domain          TEXT        NOT NULL,
    token           TEXT        NOT NULL,
    created         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    verified_at     TIMESTAMPTZ NULL,
    last_checked_at TIMESTAMPTZ NULL,
    suspended_at    TIMESTAMPTZ NULL
);

ALTER TABLE workspace_domains ADD CONSTRAINT workspace_domains_pk PRIMARY KEY (id);
ALTER TABLE workspace_domains
    ADD CONSTRAINT workspace_domains_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
CREATE UNIQUE INDEX workspace_domains_workspace_domain_idx ON workspace_domains (workspace, domain);
CREATE UNIQUE INDEX workspace_domains_verified_domain_idx ON workspace_domains (domain)
    WHERE verified_at IS NOT NULL;
CREATE INDEX workspace_domains_last_checked_at_idx ON workspace_domains (last_checked_at)
    WHERE verified_at IS NOT NULL;

ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'workspace_domain';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS workspace_domains;

DELETE FROM admin_logs WHERE subject_type IN ('workspace_domain');

ALTER TYPE admin_log_subject_type RENAME TO admin_log_subject_type_old;

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat',
    'workspace_members',
    'project',
    'workspace_group',
    'integration'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;

-- +goose StatementEnd
