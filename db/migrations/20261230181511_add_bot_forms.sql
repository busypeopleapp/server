-- +goose Up
-- +goose StatementBegin

-- The forms people fill in from the buttons of bots' messages
-- (internal/pkg/chats/README.md), deleted an hour after their last change.
CREATE TYPE chat_form_state AS ENUM (
    'waiting',
    'open',
    'done',
    'canceled',
    'failed'
);

-- A row is a form one person opened. `form` is its current step, with the
-- context that only its integration gets; NULL before the first one, and once
-- it is over. `filled` are the last values submitted, `problems` what the
-- integration said of them, by input, and `notice` what it says of the whole.
-- `answered` is whether the integration answered the last `submission` (0 for
-- the opening), and `deadline` when it is too late to.
CREATE TABLE IF NOT EXISTS chats_forms
(
    workspace   UUID            NOT NULL,
    id          UUID            NOT NULL DEFAULT uuidv7(),
    chat        UUID            NOT NULL,
    message     UUID            NOT NULL,
    "key"       TEXT            NOT NULL,
    "user"      UUID            NOT NULL,
    integration UUID            NOT NULL,
    bot         UUID            NOT NULL,
    state       chat_form_state NOT NULL,
    submission  INTEGER         NOT NULL DEFAULT 0,
    answered    BOOLEAN         NOT NULL DEFAULT FALSE,
    form        JSONB           NULL,
    filled      JSONB           NULL,
    problems    JSONB           NULL,
    notice      JSONB           NULL,
    failure     TEXT            NULL,
    opens       JSONB           NULL,
    deadline    TIMESTAMPTZ     NULL,
    created_at  TIMESTAMPTZ     NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ     NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_forms ADD CONSTRAINT chats_forms_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats_forms
    ADD CONSTRAINT chats_forms_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_forms
    ADD CONSTRAINT chats_forms_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_forms
    ADD CONSTRAINT chats_forms_bot_fk
        FOREIGN KEY (bot) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_forms
    ADD CONSTRAINT chats_forms_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_forms
    ADD CONSTRAINT chats_forms_deadline_check CHECK ((state = 'waiting') = (deadline IS NOT NULL));

ALTER TABLE chats_forms
    ADD CONSTRAINT chats_forms_open_check CHECK (state <> 'open' OR form IS NOT NULL);

-- One going on per person and button.
CREATE UNIQUE INDEX IF NOT EXISTS chats_forms_ongoing_unique
    ON chats_forms(workspace, message, "key", "user") WHERE state IN ('waiting', 'open');

-- What the sweep looks at.
CREATE INDEX IF NOT EXISTS chats_forms_deadline_index ON chats_forms(deadline) WHERE state = 'waiting';

CREATE INDEX IF NOT EXISTS chats_forms_updated_at_index ON chats_forms(updated_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_forms;

DROP TYPE IF EXISTS chat_form_state;
-- +goose StatementEnd
