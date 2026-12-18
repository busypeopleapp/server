-- +goose Up
-- +goose StatementBegin

-- Pins and polls (see internal/pkg/chats/README.md). Neither references
-- chats_messages: message partitions must stay droppable. Both are small
-- and not partitioned.

-- Pinned messages of a chat.
CREATE TABLE IF NOT EXISTS chats_pins
(
    workspace UUID        NOT NULL,
    chat      UUID        NOT NULL,
    message   UUID        NOT NULL,
    pinned_by UUID        NULL,
    pinned_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_pins ADD CONSTRAINT chats_pins_pk PRIMARY KEY (workspace, chat, message);

ALTER TABLE chats_pins
    ADD CONSTRAINT chats_pins_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_pins
    ADD CONSTRAINT chats_pins_pinned_by_fk
        FOREIGN KEY (pinned_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- A poll: a `poll` message (its body is the question) and its options.
CREATE TABLE IF NOT EXISTS chats_polls
(
    workspace UUID        NOT NULL,
    message   UUID        NOT NULL,
    chat      UUID        NOT NULL,
    options   TEXT[]      NOT NULL,
    multiple  BOOLEAN     NOT NULL DEFAULT FALSE,
    anonymous BOOLEAN     NOT NULL DEFAULT FALSE,
    closes_at TIMESTAMPTZ NULL,
    closed_at TIMESTAMPTZ NULL,
    closed_by UUID        NULL
);

ALTER TABLE chats_polls ADD CONSTRAINT chats_polls_pk PRIMARY KEY (workspace, message);

ALTER TABLE chats_polls
    ADD CONSTRAINT chats_polls_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_polls
    ADD CONSTRAINT chats_polls_options_check CHECK (cardinality(options) BETWEEN 2 AND 20);

-- Votes: one row per chosen option.
CREATE TABLE IF NOT EXISTS chats_polls_votes
(
    workspace UUID        NOT NULL,
    message   UUID        NOT NULL,
    "user"    UUID        NOT NULL,
    option    SMALLINT    NOT NULL,
    voted_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_polls_votes
    ADD CONSTRAINT chats_polls_votes_pk PRIMARY KEY (workspace, message, "user", option);

ALTER TABLE chats_polls_votes
    ADD CONSTRAINT chats_polls_votes_poll_fk
        FOREIGN KEY (workspace, message) REFERENCES chats_polls(workspace, message)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_polls_votes
    ADD CONSTRAINT chats_polls_votes_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_polls_votes;
DROP TABLE IF EXISTS chats_polls;
DROP TABLE IF EXISTS chats_pins;
-- +goose StatementEnd
