-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS otts
(
    id                     UUID                NOT NULL DEFAULT uuidv7(),
    usage                  VARCHAR(255)        NOT NULL,
    created_at             TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    expires_at             TIMESTAMPTZ         NOT NULL CHECK (expires_at > created_at),
    used_at                TIMESTAMPTZ         NULL,
    "user"                 UUID                NOT NULL
);

ALTER TABLE otts ADD CONSTRAINT otts_pk PRIMARY KEY(id);

ALTER TABLE otts
    ADD CONSTRAINT otts_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS otts;
-- +goose StatementEnd
