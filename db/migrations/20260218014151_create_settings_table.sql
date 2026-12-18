-- +goose Up
-- +goose StatementBegin
CREATE TYPE setting_type AS ENUM (
    'string',
    'uuid',
    'null_uuid',
    'uint8',
    'uint16',
    'uint32',
    'uint64',
    'int8',
    'int16',
    'int32',
    'int64',
    'float32',
    'float64',
    'bool',
    'time',
    'duration'
);

CREATE TABLE IF NOT EXISTS settings
(
    "key"                  VARCHAR(255)        NOT NULL,
    "value"                TEXT                NULL,
    "type"                 setting_type        NOT NULL,
    updated_at             TIMESTAMPTZ         NULL
);
ALTER TABLE settings ADD CONSTRAINT settings_pk PRIMARY KEY ("key");
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS settings;
DROP TYPE IF EXISTS setting_type;
-- +goose StatementEnd
