-- +goose Up
-- +goose StatementBegin

-- Plans and workspaces a SaaS manages carry its own identifier for them,
-- so its calls can be retried; null for local ones. Instance admins cannot
-- change the managed ones.
ALTER TABLE plans ADD COLUMN IF NOT EXISTS external_id TEXT NULL;
ALTER TABLE plans ADD CONSTRAINT plans_external_id_check
    CHECK (external_id IS NULL OR LENGTH(external_id) BETWEEN 1 AND 255);
CREATE UNIQUE INDEX IF NOT EXISTS plans_external_id_index ON plans (external_id);

ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS external_id TEXT NULL;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_external_id_check
    CHECK (external_id IS NULL OR LENGTH(external_id) BETWEEN 1 AND 255);
CREATE UNIQUE INDEX IF NOT EXISTS workspaces_external_id_index ON workspaces (external_id);

-- The owner the SaaS named for a managed workspace: invited as its first
-- admin, removed when the SaaS names another before they chose a password.
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS "owner" UUID NULL;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_owner_fk
    FOREIGN KEY ("owner") REFERENCES users (id) ON UPDATE CASCADE ON DELETE SET NULL;

-- The ids (`jti`) of the SaaS tokens already used, until they expire, so a
-- token cannot be replayed.
CREATE TABLE IF NOT EXISTS saas_tokens
(
    jti        TEXT        NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

ALTER TABLE saas_tokens ADD CONSTRAINT saas_tokens_pk PRIMARY KEY (jti);
CREATE INDEX IF NOT EXISTS saas_tokens_expires_at_index ON saas_tokens (expires_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS saas_tokens;
ALTER TABLE workspaces DROP COLUMN IF EXISTS "owner";
DROP INDEX IF EXISTS workspaces_external_id_index;
ALTER TABLE workspaces DROP COLUMN IF EXISTS external_id;
DROP INDEX IF EXISTS plans_external_id_index;
ALTER TABLE plans DROP COLUMN IF EXISTS external_id;

-- +goose StatementEnd
