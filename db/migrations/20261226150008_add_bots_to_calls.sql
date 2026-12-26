-- +goose Up
-- +goose StatementBegin

-- The bots of integrations in calls (internal/pkg/chats/README.md), apart
-- from the people: they only listen, to those who accepted.
CREATE TYPE chat_call_bot_left AS ENUM (
    'removed',
    'left',
    'expired',
    'integration_off',
    'call_ended'
);

CREATE TYPE chat_call_bot_answer AS ENUM (
    'accepted',
    'refused'
);

-- A row is one presence of a bot in a call, from its invitation until it
-- leaves: invited again, it gets another. `reasons` and `privacy_urls` are
-- what it says when it joins, by locale. `connected` is whether the SFU has
-- it, as of `state_at` (Unix microseconds on the SFU's clock).
CREATE TABLE IF NOT EXISTS chats_calls_bots
(
    workspace    UUID               NOT NULL,
    id           UUID               NOT NULL DEFAULT uuidv7(),
    "call"       UUID               NOT NULL,
    "user"       UUID               NOT NULL,
    integration  UUID               NOT NULL,
    project      UUID               NULL,
    invited_by   UUID               NULL,
    invited_at   TIMESTAMPTZ        NOT NULL DEFAULT NOW(),
    expires_at   TIMESTAMPTZ        NOT NULL,
    joined_at    TIMESTAMPTZ        NULL,
    connected    BOOLEAN            NOT NULL DEFAULT FALSE,
    state_at     BIGINT             NOT NULL DEFAULT 0,
    left_at      TIMESTAMPTZ        NULL,
    left_reason  chat_call_bot_left NULL,
    reasons      JSONB              NOT NULL DEFAULT '{}'::JSONB,
    privacy_urls JSONB              NOT NULL DEFAULT '{}'::JSONB
);

ALTER TABLE chats_calls_bots ADD CONSTRAINT chats_calls_bots_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats_calls_bots
    ADD CONSTRAINT chats_calls_bots_call_fk
        FOREIGN KEY (workspace, "call") REFERENCES chats_calls(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_bots
    ADD CONSTRAINT chats_calls_bots_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_bots
    ADD CONSTRAINT chats_calls_bots_integration_fk
        FOREIGN KEY (integration) REFERENCES integrations(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_bots
    ADD CONSTRAINT chats_calls_bots_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE chats_calls_bots
    ADD CONSTRAINT chats_calls_bots_invited_by_fk
        FOREIGN KEY (invited_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE chats_calls_bots
    ADD CONSTRAINT chats_calls_bots_left_check CHECK ((left_at IS NULL) = (left_reason IS NULL));

-- A bot is in a call once.
CREATE UNIQUE INDEX IF NOT EXISTS chats_calls_bots_present_unique
    ON chats_calls_bots(workspace, "call", "user") WHERE left_at IS NULL;

CREATE INDEX IF NOT EXISTS chats_calls_bots_call_index ON chats_calls_bots(workspace, "call");

-- What the sweep looks at.
CREATE INDEX IF NOT EXISTS chats_calls_bots_ongoing_index ON chats_calls_bots(expires_at) WHERE left_at IS NULL;

-- Every answer of a person to a bot that asks for their audio, numbered:
-- the last one counts, and who has none is not heard. The locales are those
-- of the reason and of the link they were shown. A guest's go with them.
CREATE TABLE IF NOT EXISTS chats_calls_bots_answers
(
    workspace      UUID                 NOT NULL,
    id             UUID                 NOT NULL DEFAULT uuidv7(),
    bot            UUID                 NOT NULL,
    "user"         UUID                 NULL,
    guest          UUID                 NULL,
    "number"       BIGINT               NOT NULL,
    answer         chat_call_bot_answer NOT NULL,
    reason_locale  TEXT                 NOT NULL,
    privacy_locale TEXT                 NOT NULL,
    answered_at    TIMESTAMPTZ          NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_calls_bots_answers ADD CONSTRAINT chats_calls_bots_answers_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats_calls_bots_answers
    ADD CONSTRAINT chats_calls_bots_answers_bot_fk
        FOREIGN KEY (workspace, bot) REFERENCES chats_calls_bots(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_bots_answers
    ADD CONSTRAINT chats_calls_bots_answers_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_bots_answers
    ADD CONSTRAINT chats_calls_bots_answers_guest_fk
        FOREIGN KEY (workspace, guest) REFERENCES guests(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_bots_answers
    ADD CONSTRAINT chats_calls_bots_answers_person_check CHECK (NUM_NONNULLS("user", guest) = 1);

ALTER TABLE chats_calls_bots_answers
    ADD CONSTRAINT chats_calls_bots_answers_number_check CHECK ("number" > 0);

CREATE UNIQUE INDEX IF NOT EXISTS chats_calls_bots_answers_number_unique
    ON chats_calls_bots_answers(workspace, bot, "user", guest, "number") NULLS NOT DISTINCT;

CREATE INDEX IF NOT EXISTS chats_calls_bots_answers_guest_index
    ON chats_calls_bots_answers(workspace, guest) WHERE guest IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_calls_bots_answers;
DROP TABLE IF EXISTS chats_calls_bots;
DROP TYPE IF EXISTS chat_call_bot_answer;
DROP TYPE IF EXISTS chat_call_bot_left;
-- +goose StatementEnd
