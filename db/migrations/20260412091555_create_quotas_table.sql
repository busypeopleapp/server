-- +goose Up
-- +goose StatementBegin
CREATE TABLE quotas
(
    id             UUID              NOT NULL DEFAULT uuidv7(),
    "name"         VARCHAR(256)      NOT NULL,
    users          INTEGER           NULL CHECK (users >= 0),
    storage        BIGINT            NULL CHECK (storage >= 0),
    messages       BIGINT            NULL CHECK (messages >= 0),
    projects       INTEGER           NULL CHECK (projects >= 0),
    documents      INTEGER           NULL CHECK (documents >= 0),
    created_at     TIMESTAMPTZ       NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ       NOT NULL DEFAULT NOW()
);

ALTER TABLE quotas ADD CONSTRAINT quotas_pk PRIMARY KEY (id);
ALTER TABLE quotas ADD CONSTRAINT quotas_name_unique UNIQUE ("name");
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS quotas;
-- +goose StatementEnd
