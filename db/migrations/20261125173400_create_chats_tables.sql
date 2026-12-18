-- +goose Up
-- +goose StatementBegin

-- See internal/pkg/chats/README.md. Every chat table carries
-- `workspace`, part of every key, so the data can later be distributed by workspace.

CREATE TYPE chat_kind AS ENUM (
    'direct',
    'group',
    'channel',
    'topic'
);

CREATE TYPE chat_visibility AS ENUM (
    'public',
    'closed',
    'private'
);

CREATE TYPE chat_state AS ENUM (
    'open',
    'closed',
    'archived'
);

CREATE TYPE chat_member_role AS ENUM (
    'admin',
    'member'
);

CREATE TYPE chat_notify AS ENUM (
    'all',
    'mentions',
    'none'
);

CREATE TYPE chat_message_kind AS ENUM (
    'text',
    'system',
    'encrypted',
    'call',
    'poll',
    'gif'
);

CREATE TYPE chat_call_kind AS ENUM (
    'audio',
    'video'
);

-- Lowest UUIDv7 of a timestamp: its 48-bit millisecond prefix followed by
-- zeros. Monthly partitions of the chat tables are ranges of these.
CREATE OR REPLACE FUNCTION chats_uuidv7_floor(ts TIMESTAMPTZ) RETURNS UUID
    LANGUAGE SQL IMMUTABLE STRICT
AS $$
    SELECT (LPAD(TO_HEX((EXTRACT(EPOCH FROM ts) * 1000)::BIGINT), 12, '0') || REPEAT('0', 20))::UUID
$$;

-- Chats ----------------------------------------------------------------

CREATE TABLE IF NOT EXISTS chats
(
    workspace          UUID            NOT NULL,
    id                 UUID            NOT NULL DEFAULT uuidv7(),
    kind               chat_kind       NOT NULL,
    visibility         chat_visibility NOT NULL,
    state              chat_state      NOT NULL DEFAULT 'open',
    name               TEXT            NULL,
    description        TEXT            NULL,
    created_by         UUID            NULL,
    subject_type       TEXT            NULL,
    subject_id         UUID            NULL,
    direct_key         TEXT            NULL,
    members_can_invite BOOLEAN         NOT NULL DEFAULT FALSE,
    last_seq           BIGINT          NOT NULL DEFAULT 0,
    last_message_at    TIMESTAMPTZ     NULL,
    messages_count     BIGINT          NOT NULL DEFAULT 0,
    mls_epoch          BIGINT          NULL,
    created_at         TIMESTAMPTZ     NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ     NOT NULL DEFAULT NOW()
);

ALTER TABLE chats ADD CONSTRAINT chats_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats
    ADD CONSTRAINT chats_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats
    ADD CONSTRAINT chats_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- A direct chat has no name; a channel has one.
ALTER TABLE chats
    ADD CONSTRAINT chats_name_check CHECK (
        (kind <> 'direct' OR name IS NULL) AND (kind <> 'channel' OR name IS NOT NULL)
    );

-- Direct chats and groups are never public; topics are always closed.
ALTER TABLE chats
    ADD CONSTRAINT chats_visibility_check CHECK (
        (kind NOT IN ('direct', 'group') OR visibility <> 'public')
        AND (kind <> 'topic' OR visibility = 'closed')
    );

-- `direct_key` (the sorted user pair) identifies direct chats; a subject
-- identifies topics; private chats carry their MLS epoch.
ALTER TABLE chats
    ADD CONSTRAINT chats_direct_key_check CHECK ((kind = 'direct') = (direct_key IS NOT NULL));

ALTER TABLE chats
    ADD CONSTRAINT chats_subject_check CHECK (
        (kind = 'topic') = (subject_type IS NOT NULL AND subject_id IS NOT NULL)
    );

ALTER TABLE chats
    ADD CONSTRAINT chats_mls_epoch_check CHECK ((visibility = 'private') = (mls_epoch IS NOT NULL));

CREATE UNIQUE INDEX IF NOT EXISTS chats_direct_key_unique
    ON chats(workspace, direct_key) WHERE direct_key IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS chats_subject_unique
    ON chats(workspace, subject_type, subject_id) WHERE subject_type IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS chats_channel_name_unique
    ON chats(workspace, LOWER(name)) WHERE kind = 'channel';

CREATE INDEX IF NOT EXISTS chats_directory_index
    ON chats(workspace, LOWER(name)) WHERE kind = 'channel' AND visibility = 'public';

-- Members ----------------------------------------------------------------

CREATE TABLE IF NOT EXISTS chats_members
(
    workspace     UUID             NOT NULL,
    chat          UUID             NOT NULL,
    "user"        UUID             NOT NULL,
    role          chat_member_role NOT NULL DEFAULT 'member',
    joined_at     TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    last_read_seq BIGINT           NOT NULL DEFAULT 0,
    notify        chat_notify      NOT NULL DEFAULT 'all',
    muted_until   TIMESTAMPTZ      NULL,
    hidden        BOOLEAN          NOT NULL DEFAULT FALSE
);

ALTER TABLE chats_members ADD CONSTRAINT chats_members_pk PRIMARY KEY (workspace, chat, "user");

ALTER TABLE chats_members
    ADD CONSTRAINT chats_members_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_members
    ADD CONSTRAINT chats_members_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- A user's chats.
CREATE INDEX IF NOT EXISTS chats_members_user_index ON chats_members(workspace, "user");

CREATE TABLE IF NOT EXISTS chats_bans
(
    workspace  UUID        NOT NULL,
    chat       UUID        NOT NULL,
    "user"     UUID        NOT NULL,
    banned_by  UUID        NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE chats_bans ADD CONSTRAINT chats_bans_pk PRIMARY KEY (workspace, chat, "user");

ALTER TABLE chats_bans
    ADD CONSTRAINT chats_bans_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_bans
    ADD CONSTRAINT chats_bans_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_bans
    ADD CONSTRAINT chats_bans_banned_by_fk
        FOREIGN KEY (banned_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- Messages (partitioned by month on their UUIDv7 id) ---------------------

CREATE TABLE IF NOT EXISTS chats_messages
(
    workspace            UUID              NOT NULL,
    id                   UUID              NOT NULL,
    chat                 UUID              NOT NULL,
    seq                  BIGINT            NOT NULL,
    author               UUID              NULL,
    kind                 chat_message_kind NOT NULL,
    body                 TEXT              NULL,
    mentions             UUID[]            NOT NULL DEFAULT '{}',
    mention_channel      BOOLEAN           NOT NULL DEFAULT FALSE,
    mention_here         BOOLEAN           NOT NULL DEFAULT FALSE,
    payload              JSONB             NULL,
    ciphertext           BYTEA             NULL,
    epoch                BIGINT            NULL,
    thread_root          UUID              NULL,
    reply_to             UUID              NULL,
    thread_replies_count INTEGER           NOT NULL DEFAULT 0,
    thread_last_reply_at TIMESTAMPTZ       NULL,
    edited_at            TIMESTAMPTZ       NULL,
    deleted_at           TIMESTAMPTZ       NULL,
    deleted_by           UUID              NULL,
    created_at           TIMESTAMPTZ       NOT NULL DEFAULT NOW()
) PARTITION BY RANGE (id);

ALTER TABLE chats_messages ADD CONSTRAINT chats_messages_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats_messages
    ADD CONSTRAINT chats_messages_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_messages
    ADD CONSTRAINT chats_messages_author_fk
        FOREIGN KEY (author) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- A chat's timeline, and a thread's replies.
CREATE INDEX IF NOT EXISTS chats_messages_chat_seq_index ON chats_messages(workspace, chat, seq);

CREATE INDEX IF NOT EXISTS chats_messages_thread_index
    ON chats_messages(workspace, thread_root, seq) WHERE thread_root IS NOT NULL;

-- Previous versions of edited messages, readable by their author and admins.
CREATE TABLE IF NOT EXISTS chats_messages_edits
(
    workspace  UUID        NOT NULL,
    message    UUID        NOT NULL,
    version    INTEGER     NOT NULL,
    body       TEXT        NULL,
    mentions   UUID[]      NOT NULL DEFAULT '{}',
    ciphertext BYTEA       NULL,
    edited_by  UUID        NULL,
    edited_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
) PARTITION BY RANGE (message);

ALTER TABLE chats_messages_edits
    ADD CONSTRAINT chats_messages_edits_pk PRIMARY KEY (workspace, message, version);

ALTER TABLE chats_messages_edits
    ADD CONSTRAINT chats_messages_edits_message_fk
        FOREIGN KEY (workspace, message) REFERENCES chats_messages(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE TABLE IF NOT EXISTS chats_messages_reactions
(
    workspace  UUID        NOT NULL,
    message    UUID        NOT NULL,
    "user"     UUID        NOT NULL,
    emoji      TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
) PARTITION BY RANGE (message);

ALTER TABLE chats_messages_reactions
    ADD CONSTRAINT chats_messages_reactions_pk PRIMARY KEY (workspace, message, "user", emoji);

ALTER TABLE chats_messages_reactions
    ADD CONSTRAINT chats_messages_reactions_message_fk
        FOREIGN KEY (workspace, message) REFERENCES chats_messages(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_messages_reactions
    ADD CONSTRAINT chats_messages_reactions_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE TABLE IF NOT EXISTS chats_messages_files
(
    workspace UUID     NOT NULL,
    message   UUID     NOT NULL,
    file      UUID     NOT NULL,
    position  SMALLINT NOT NULL
) PARTITION BY RANGE (message);

ALTER TABLE chats_messages_files
    ADD CONSTRAINT chats_messages_files_pk PRIMARY KEY (workspace, message, file);

ALTER TABLE chats_messages_files
    ADD CONSTRAINT chats_messages_files_message_fk
        FOREIGN KEY (workspace, message) REFERENCES chats_messages(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_messages_files
    ADD CONSTRAINT chats_messages_files_file_fk
        FOREIGN KEY (file) REFERENCES files(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- Change log that clients catch up from, by chat and seq. `recipients`
-- restricts an event to some users (a read position goes to the reader's
-- other devices only); NULL means every member.
CREATE TABLE IF NOT EXISTS chats_events
(
    workspace  UUID        NOT NULL,
    id         UUID        NOT NULL DEFAULT uuidv7(),
    chat       UUID        NOT NULL,
    seq        BIGINT      NOT NULL,
    "type"     TEXT        NOT NULL,
    "data"     JSONB       NOT NULL DEFAULT '{}'::JSONB,
    recipients UUID[]      NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
) PARTITION BY RANGE (id);

ALTER TABLE chats_events ADD CONSTRAINT chats_events_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats_events
    ADD CONSTRAINT chats_events_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS chats_events_chat_seq_index ON chats_events(workspace, chat, seq);

-- Threads ----------------------------------------------------------------

-- `root` is not a foreign key: message partitions must stay droppable.
CREATE TABLE IF NOT EXISTS chats_threads_followers
(
    workspace     UUID   NOT NULL,
    chat          UUID   NOT NULL,
    root          UUID   NOT NULL,
    "user"        UUID   NOT NULL,
    last_read_seq BIGINT NOT NULL DEFAULT 0
);

ALTER TABLE chats_threads_followers
    ADD CONSTRAINT chats_threads_followers_pk PRIMARY KEY (workspace, root, "user");

ALTER TABLE chats_threads_followers
    ADD CONSTRAINT chats_threads_followers_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_threads_followers
    ADD CONSTRAINT chats_threads_followers_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS chats_threads_followers_user_index
    ON chats_threads_followers(workspace, "user");

-- Calls (foundations only) ------------------------------------------------

CREATE TABLE IF NOT EXISTS chats_calls
(
    workspace  UUID           NOT NULL,
    id         UUID           NOT NULL DEFAULT uuidv7(),
    chat       UUID           NOT NULL,
    kind       chat_call_kind NOT NULL,
    started_by UUID           NULL,
    started_at TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    ended_at   TIMESTAMPTZ    NULL
);

ALTER TABLE chats_calls ADD CONSTRAINT chats_calls_pk PRIMARY KEY (workspace, id);

ALTER TABLE chats_calls
    ADD CONSTRAINT chats_calls_chat_fk
        FOREIGN KEY (workspace, chat) REFERENCES chats(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls
    ADD CONSTRAINT chats_calls_started_by_fk
        FOREIGN KEY (started_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS chats_calls_participants
(
    workspace UUID        NOT NULL,
    "call"    UUID        NOT NULL,
    "user"    UUID        NOT NULL,
    device    TEXT        NOT NULL,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    left_at   TIMESTAMPTZ NULL
);

ALTER TABLE chats_calls_participants
    ADD CONSTRAINT chats_calls_participants_pk PRIMARY KEY (workspace, "call", "user", device, joined_at);

ALTER TABLE chats_calls_participants
    ADD CONSTRAINT chats_calls_participants_call_fk
        FOREIGN KEY (workspace, "call") REFERENCES chats_calls(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_participants
    ADD CONSTRAINT chats_calls_participants_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- Partitions ---------------------------------------------------------------

-- Creates the monthly partitions of every partitioned chat table, from the
-- current month to `months_ahead` months later. Idempotent; run by the
-- chats partitions job (under a single-instance lock) and here.
CREATE OR REPLACE FUNCTION chats_ensure_partitions(months_ahead INTEGER) RETURNS VOID
    LANGUAGE plpgsql
AS $$
DECLARE
    tbl         TEXT;
    month_start TIMESTAMPTZ;
    i           INTEGER;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'chats_messages',
        'chats_messages_edits',
        'chats_messages_reactions',
        'chats_messages_files',
        'chats_events'
    ] LOOP
        FOR i IN 0..months_ahead LOOP
            month_start := DATE_TRUNC('month', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'
                + MAKE_INTERVAL(months => i);
            EXECUTE FORMAT(
                'CREATE TABLE IF NOT EXISTS %I PARTITION OF %I FOR VALUES FROM (%L) TO (%L)',
                tbl || '_' || TO_CHAR(month_start AT TIME ZONE 'UTC', '"y"YYYY"m"MM'),
                tbl,
                chats_uuidv7_floor(month_start),
                chats_uuidv7_floor(month_start + INTERVAL '1 month')
            );
        END LOOP;
    END LOOP;
END;
$$;

-- Drops the monthly partitions of `tbl` that ended more than `keep_months`
-- months ago. Returns the number of dropped partitions.
CREATE OR REPLACE FUNCTION chats_drop_partitions_before(tbl TEXT, keep_months INTEGER) RETURNS INTEGER
    LANGUAGE plpgsql
AS $$
DECLARE
    part    RECORD;
    limit_m TEXT;
    dropped INTEGER := 0;
BEGIN
    limit_m := TO_CHAR(
        DATE_TRUNC('month', NOW() AT TIME ZONE 'UTC') - MAKE_INTERVAL(months => keep_months),
        '"y"YYYY"m"MM'
    );
    FOR part IN
        SELECT c.relname
        FROM pg_inherits i
        JOIN pg_class c ON c.oid = i.inhrelid
        JOIN pg_class p ON p.oid = i.inhparent
        WHERE p.relname = tbl AND c.relname ~ ('^' || tbl || '_y[0-9]{4}m[0-9]{2}$')
    LOOP
        IF SUBSTRING(part.relname FROM '_(y[0-9]{4}m[0-9]{2})$') < limit_m THEN
            EXECUTE FORMAT('DROP TABLE IF EXISTS %I', part.relname);
            dropped := dropped + 1;
        END IF;
    END LOOP;
    RETURN dropped;
END;
$$;

-- Catch-all partitions, so a row outside the monthly ones never fails;
-- the partitions job warns when they hold rows.
CREATE TABLE IF NOT EXISTS chats_messages_default PARTITION OF chats_messages DEFAULT;
CREATE TABLE IF NOT EXISTS chats_messages_edits_default PARTITION OF chats_messages_edits DEFAULT;
CREATE TABLE IF NOT EXISTS chats_messages_reactions_default PARTITION OF chats_messages_reactions DEFAULT;
CREATE TABLE IF NOT EXISTS chats_messages_files_default PARTITION OF chats_messages_files DEFAULT;
CREATE TABLE IF NOT EXISTS chats_events_default PARTITION OF chats_events DEFAULT;

SELECT chats_ensure_partitions(3);

-- Admin log entries about chats (workspace admins joining non-private
-- chats, managing members) use the existing `chat` subject type.

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_calls_participants;
DROP TABLE IF EXISTS chats_calls;
DROP TABLE IF EXISTS chats_threads_followers;
DROP TABLE IF EXISTS chats_events;
DROP TABLE IF EXISTS chats_messages_files;
DROP TABLE IF EXISTS chats_messages_reactions;
DROP TABLE IF EXISTS chats_messages_edits;
DROP TABLE IF EXISTS chats_messages;
DROP TABLE IF EXISTS chats_bans;
DROP TABLE IF EXISTS chats_members;
DROP TABLE IF EXISTS chats;
DROP FUNCTION IF EXISTS chats_drop_partitions_before(TEXT, INTEGER);
DROP FUNCTION IF EXISTS chats_ensure_partitions(INTEGER);
DROP FUNCTION IF EXISTS chats_uuidv7_floor(TIMESTAMPTZ);
DROP TYPE IF EXISTS chat_call_kind;
DROP TYPE IF EXISTS chat_message_kind;
DROP TYPE IF EXISTS chat_notify;
DROP TYPE IF EXISTS chat_member_role;
DROP TYPE IF EXISTS chat_state;
DROP TYPE IF EXISTS chat_visibility;
DROP TYPE IF EXISTS chat_kind;
-- +goose StatementEnd
