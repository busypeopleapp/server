-- +goose Up
-- +goose StatementBegin

-- Email notifications of chats (see internal/pkg/chats/README.md):
-- each user chooses, per workspace, how they are told about what they did
-- not read. No row means the default, `batched`.
CREATE TYPE chat_email_mode AS ENUM (
    'batched',
    'daily',
    'off'
);

CREATE TABLE IF NOT EXISTS chats_email_prefs
(
    workspace       UUID            NOT NULL,
    "user"          UUID            NOT NULL,
    mode            chat_email_mode NOT NULL DEFAULT 'batched',
    -- When the last email was sent, which spaces them out.
    last_emailed_at TIMESTAMPTZ     NULL,
    -- Messages up to this date were considered for an email already: none
    -- is emailed twice.
    emailed_until   TIMESTAMPTZ     NULL
);

ALTER TABLE chats_email_prefs ADD CONSTRAINT chats_email_prefs_pk PRIMARY KEY (workspace, "user");

ALTER TABLE chats_email_prefs
    ADD CONSTRAINT chats_email_prefs_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_email_prefs
    ADD CONSTRAINT chats_email_prefs_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_email_prefs;
DROP TYPE IF EXISTS chat_email_mode;
-- +goose StatementEnd
