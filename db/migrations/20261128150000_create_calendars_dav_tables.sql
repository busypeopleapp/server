-- +goose Up
-- +goose StatementBegin

-- CalDAV app passwords (internal/pkg/calendars/README.md): the password a
-- member gives a calendar app to read their calendars of one workspace,
-- read-only. Only the SHA-256 of the password is kept: it is shown once.
CREATE TABLE IF NOT EXISTS calendars_app_passwords
(
    workspace    UUID        NOT NULL,
    id           UUID        NOT NULL DEFAULT uuidv7(),
    "user"       UUID        NOT NULL,
    name         TEXT        NOT NULL,
    token_hash   BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ NULL
);

ALTER TABLE calendars_app_passwords ADD CONSTRAINT calendars_app_passwords_pk PRIMARY KEY (workspace, id);

ALTER TABLE calendars_app_passwords
    ADD CONSTRAINT calendars_app_passwords_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_app_passwords
    ADD CONSTRAINT calendars_app_passwords_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE UNIQUE INDEX IF NOT EXISTS calendars_app_passwords_token_unique ON calendars_app_passwords(token_hash);
CREATE INDEX IF NOT EXISTS calendars_app_passwords_user_index ON calendars_app_passwords(workspace, "user");

-- CalDAV sync states: what a collection held when its sync token was
-- given to a member, so a later sync-collection returns what changed
-- since. `names` and `etags` go by index. Kept 30 days after the token was
-- last given.
CREATE TABLE IF NOT EXISTS calendars_sync_states
(
    workspace  UUID        NOT NULL,
    "user"     UUID        NOT NULL,
    collection TEXT        NOT NULL,
    token      TEXT        NOT NULL,
    names      TEXT[]      NOT NULL,
    etags      TEXT[]      NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE calendars_sync_states
    ADD CONSTRAINT calendars_sync_states_pk PRIMARY KEY (workspace, "user", collection, token);

ALTER TABLE calendars_sync_states
    ADD CONSTRAINT calendars_sync_states_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_sync_states
    ADD CONSTRAINT calendars_sync_states_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS calendars_sync_states;
DROP TABLE IF EXISTS calendars_app_passwords;
-- +goose StatementEnd
