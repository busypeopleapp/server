-- +goose Up
-- +goose StatementBegin
CREATE TABLE users
(
    id             UUID              NOT NULL DEFAULT uuidv7(),
    email          VARCHAR(256)      NOT NULL,
    password       TEXT,
    instance_admin BOOLEAN           NOT NULL,
    created_at     TIMESTAMPTZ       NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ       NOT NULL DEFAULT NOW(),
    active         BOOLEAN           NOT NULL DEFAULT FALSE,
    locale         locale
);

ALTER TABLE users ADD CONSTRAINT users_pk PRIMARY KEY (id);
ALTER TABLE users ADD CONSTRAINT users_email_lowercase_check CHECK (email = LOWER(email));

CREATE UNIQUE INDEX users_email_unique ON users (email);
CREATE INDEX users_created_at_idx ON users (created_at);
CREATE INDEX users_email_trgm ON users USING GIN (email gin_trgm_ops);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS users;
-- +goose StatementEnd
