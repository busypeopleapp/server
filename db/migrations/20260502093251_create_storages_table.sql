-- +goose Up
-- +goose StatementBegin
CREATE TYPE storage_type AS ENUM (
    'local',
    's3'
);

CREATE TABLE IF NOT EXISTS storages
(
    id             UUID                        NOT NULL DEFAULT uuidv7(),
    is_default     BOOL                        NOT NULL DEFAULT FALSE,
    "type"         storage_type                NOT NULL,
    name           VARCHAR(128)                NOT NULL,
    settings       JSONB                       NOT NULL DEFAULT '{}'::JSONB,
    used_bytes     BIGINT                      NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ                 NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ                 NOT NULL DEFAULT NOW()
);

ALTER TABLE storages ADD CONSTRAINT storages_pk PRIMARY KEY (id);
ALTER TABLE storages ADD CONSTRAINT storages_name_unique UNIQUE (name);
ALTER TABLE storages ADD CONSTRAINT storages_used_bytes_check CHECK (used_bytes >= 0);

CREATE UNIQUE INDEX IF NOT EXISTS storages_single_default_unique
    ON storages (is_default) WHERE is_default IS TRUE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS storages;
DROP TYPE IF EXISTS storage_type;
-- +goose StatementEnd
