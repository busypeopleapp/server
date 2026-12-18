-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS outbox
(
    id                     UUID                NOT NULL DEFAULT uuidv7(),
    created_at             TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    published_at           TIMESTAMPTZ         NULL,
    channel                VARCHAR(255)        NOT NULL,
    priority               SMALLINT            NOT NULL DEFAULT 255 CHECK (priority BETWEEN 0 AND 255),
    "type"                 VARCHAR(255)        NOT NULL,
    correlation_id         UUID                NULL,
    "data"                 BYTEA               NOT NULL,
    retries                SMALLINT            NOT NULL DEFAULT 0 CHECK (retries BETWEEN 0 AND 255),
    fatal                  BOOLEAN             NOT NULL DEFAULT FALSE
);

ALTER TABLE outbox ADD CONSTRAINT outbox_pk PRIMARY KEY (id);

CREATE INDEX IF NOT EXISTS outbox_to_send_idx ON outbox(published_at, priority, fatal, retries);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS outbox;
-- +goose StatementEnd
