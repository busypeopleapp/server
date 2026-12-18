-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS "sessions"
(
    id                     UUID                NOT NULL DEFAULT uuidv7(),
    "user"                 UUID                NOT NULL,
    created                TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    updated                TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    expiration             TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    long                   BOOLEAN             NOT NULL DEFAULT FALSE,
    workspace              UUID                NULL
);

ALTER TABLE "sessions" ADD CONSTRAINT sessions_pk PRIMARY KEY (id);

ALTER TABLE "sessions" DROP CONSTRAINT IF EXISTS sessions_user_fk;
ALTER TABLE "sessions"
    ADD CONSTRAINT sessions_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS sessions_expiration_index ON sessions(expiration);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS "sessions";
-- +goose StatementEnd
