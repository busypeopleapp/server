-- +goose Up
-- +goose StatementBegin

-- Identities of a user at an identity provider: a social provider
-- (`google`, `apple`, `microsoft`, `linkedin`, `github`) for now, a
-- workspace's own connection later (`connection`). An identity is found by
-- its subject at the provider, never by its email, which is kept for
-- display. See internal/pkg/signin/README.md.
CREATE TABLE IF NOT EXISTS auth_identities
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    "user"     UUID        NOT NULL,
    provider   TEXT        NOT NULL,
    subject    TEXT        NOT NULL,
    connection UUID        NULL,
    email      TEXT        NOT NULL,
    created    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used  TIMESTAMPTZ NULL
);

ALTER TABLE auth_identities ADD CONSTRAINT auth_identities_pk PRIMARY KEY (id);
ALTER TABLE auth_identities
    ADD CONSTRAINT auth_identities_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
CREATE UNIQUE INDEX auth_identities_provider_subject_idx ON auth_identities (provider, subject);
CREATE INDEX auth_identities_user_idx ON auth_identities ("user");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS auth_identities;

-- +goose StatementEnd
