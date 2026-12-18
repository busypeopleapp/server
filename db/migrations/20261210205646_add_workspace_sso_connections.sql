-- +goose Up
-- +goose StatementBegin

-- A workspace's own identity providers (enterprise connections): OpenID
-- Connect for now, SAML and LDAP later. config is the JSON configuration of
-- the kind, encrypted under the instance's sensitive key as sensitive
-- settings are. See internal/pkg/connections/README.md.
CREATE TABLE IF NOT EXISTS workspace_sso_connections
(
    id        UUID        NOT NULL DEFAULT uuidv7(),
    workspace UUID        NOT NULL,
    kind      TEXT        NOT NULL,
    name      TEXT        NOT NULL,
    config    TEXT        NOT NULL,
    enabled   BOOLEAN     NOT NULL DEFAULT FALSE,
    created   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE workspace_sso_connections ADD CONSTRAINT workspace_sso_connections_pk PRIMARY KEY (id);
ALTER TABLE workspace_sso_connections
    ADD CONSTRAINT workspace_sso_connections_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE workspace_sso_connections
    ADD CONSTRAINT workspace_sso_connections_kind_check CHECK (kind IN ('oidc', 'saml', 'ldap'));
CREATE INDEX workspace_sso_connections_workspace_idx ON workspace_sso_connections (workspace);

-- An identity at a connection goes with it.
ALTER TABLE auth_identities
    ADD CONSTRAINT auth_identities_connection_fk
        FOREIGN KEY (connection) REFERENCES workspace_sso_connections(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
CREATE INDEX auth_identities_connection_idx ON auth_identities (connection);

-- The identity provider's refresh token (encrypted), to check at each
-- session refresh that the user is still allowed there.
ALTER TABLE auth_identities ADD COLUMN IF NOT EXISTS refresh_token TEXT NULL;

ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'workspace_sso_connection';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM auth_identities WHERE connection IS NOT NULL;
ALTER TABLE auth_identities DROP COLUMN IF EXISTS refresh_token;
DROP INDEX IF EXISTS auth_identities_connection_idx;
ALTER TABLE auth_identities DROP CONSTRAINT IF EXISTS auth_identities_connection_fk;
DELETE FROM sessions WHERE method LIKE 'oidc:%';

DROP TABLE IF EXISTS workspace_sso_connections;

DELETE FROM admin_logs WHERE subject_type IN ('workspace_sso_connection');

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
    'integration',
    'workspace_domain'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;

-- +goose StatementEnd
