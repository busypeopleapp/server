-- +goose Up
-- +goose StatementBegin

-- A user is a person or the bot of an integration. A bot has no password
-- and an address under bots.invalid, which no mail reaches: it never signs
-- in. See internal/pkg/integrations/README.md.
CREATE TYPE user_kind AS ENUM ('person', 'bot');

ALTER TABLE users ADD COLUMN kind user_kind NOT NULL DEFAULT 'person';

-- An integration added to a workspace: a service run outside the server,
-- described by the manifest at `manifest_url`, acting as its bot user
-- `bot`. `manifest` is the manifest its admins approved, `pending_manifest`
-- one asking for more scopes or events, waiting for their approval.
--
-- `state` is `setup_pending` until the integration exchanged its setup
-- code, then `active`. `secret_hash` is the SHA-256 of its client secret
-- (NULL before the exchange); `secret_generation` changes with each new
-- secret, and with it the signing secret derived from it. `removed_at` is
-- set when its admins removed it: the row stays, so adding the same
-- manifest again brings back the same bot.
CREATE TABLE IF NOT EXISTS integrations
(
    id                  UUID        NOT NULL DEFAULT uuidv7(),
    workspace           UUID        NOT NULL,
    bot                 UUID        NOT NULL,
    manifest_url        TEXT        NOT NULL,
    handle              TEXT        NOT NULL,
    manifest            JSONB       NOT NULL,
    manifest_digest     TEXT        NOT NULL,
    pending_manifest    JSONB       NULL,
    pending_digest      TEXT        NULL,
    state               TEXT        NOT NULL DEFAULT 'setup_pending',
    secret_hash         BYTEA       NULL,
    secret_generation   INTEGER     NOT NULL DEFAULT 0,
    logo                BYTEA       NULL,
    logo_hash           TEXT        NULL,
    logo_source         TEXT        NULL,
    manifest_fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    manifest_warning    TEXT        NULL,
    manifest_warning_at TIMESTAMPTZ NULL,
    added_by            UUID        NULL,
    added_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    removed_at          TIMESTAMPTZ NULL,
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE integrations ADD CONSTRAINT integrations_pk PRIMARY KEY (id);
ALTER TABLE integrations ADD CONSTRAINT integrations_state_check CHECK (state IN ('setup_pending', 'active'));
ALTER TABLE integrations ADD CONSTRAINT integrations_bot_unique UNIQUE (bot);
ALTER TABLE integrations ADD CONSTRAINT integrations_workspace_manifest_url_unique UNIQUE (workspace, manifest_url);
ALTER TABLE integrations
    ADD CONSTRAINT integrations_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE integrations
    ADD CONSTRAINT integrations_bot_fk
        FOREIGN KEY (bot) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE integrations
    ADD CONSTRAINT integrations_added_by_fk
        FOREIGN KEY (added_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- A handle is unique among the integrations in place; a removed one gives
-- its handle up, and gets another one if it is taken when added again.
CREATE UNIQUE INDEX IF NOT EXISTS integrations_workspace_handle_unique
    ON integrations(workspace, handle) WHERE removed_at IS NULL;
-- The manifests due a fetch.
CREATE INDEX IF NOT EXISTS integrations_manifest_fetched_at_index
    ON integrations(manifest_fetched_at) WHERE removed_at IS NULL;

-- The access tokens of an integration (client credentials), kept as their
-- SHA-256. Expired ones are deleted by the cleaner; a new secret or the
-- removal of the integration deletes them all.
CREATE TABLE IF NOT EXISTS integrations_tokens
(
    token       BYTEA       NOT NULL,
    integration UUID        NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE integrations_tokens ADD CONSTRAINT integrations_tokens_pk PRIMARY KEY (token);
ALTER TABLE integrations_tokens
    ADD CONSTRAINT integrations_tokens_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS integrations_tokens_integration_index ON integrations_tokens(integration);
CREATE INDEX IF NOT EXISTS integrations_tokens_expires_at_index ON integrations_tokens(expires_at);

ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'integration';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS integrations_tokens;
DROP TABLE IF EXISTS integrations;

DELETE FROM users WHERE kind = 'bot';
ALTER TABLE users DROP COLUMN IF EXISTS kind;
DROP TYPE IF EXISTS user_kind;

DELETE FROM admin_logs WHERE subject_type IN ('integration');

ALTER TYPE admin_log_subject_type RENAME TO admin_log_subject_type_old;

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat',
    'workspace_members',
    'project',
    'workspace_group'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;

-- +goose StatementEnd
