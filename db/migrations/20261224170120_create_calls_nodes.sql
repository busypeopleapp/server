-- +goose Up
-- +goose StatementBegin

-- The servers that carry the calls: SFUs (media) and TURN servers (relays),
-- which connect to the API with a key of their own.
-- See internal/pkg/callnodes/README.md.
CREATE TYPE call_node_kind AS ENUM (
    'sfu',
    'turn'
);

-- What an instance admin wants of a node: a draining one gets no new call.
-- Its health is not stored, it follows from last_seen_at and down_since.
CREATE TYPE call_node_state AS ENUM (
    'active',
    'draining'
);

CREATE TABLE IF NOT EXISTS calls_nodes
(
    id                UUID            NOT NULL DEFAULT uuidv7(),
    kind              call_node_kind  NOT NULL,
    name              VARCHAR(128)    NOT NULL,
    embedded          BOOLEAN         NOT NULL DEFAULT FALSE,
    url               TEXT            NULL,
    turn_urls         TEXT[]          NOT NULL DEFAULT '{}',
    region            VARCHAR(64)     NULL,
    capacity          INTEGER         NOT NULL,
    state             call_node_state NOT NULL DEFAULT 'active',
    state_changed_at  TIMESTAMPTZ     NOT NULL DEFAULT NOW(),
    from_init         BOOLEAN         NOT NULL DEFAULT FALSE,
    key_hash          BYTEA           NULL,
    next_key_hash     BYTEA           NULL,
    "session"         UUID            NULL,
    boot_id           UUID            NULL,
    previous_boot_id  UUID            NULL,
    key_conflict_at   TIMESTAMPTZ     NULL,
    last_seen_at      TIMESTAMPTZ     NULL,
    down_since        TIMESTAMPTZ     NULL,
    health_checked_at TIMESTAMPTZ     NULL,
    acked_key         TEXT            NULL,
    status            JSONB           NOT NULL DEFAULT '{}',
    created_at        TIMESTAMPTZ     NOT NULL DEFAULT NOW()
);

ALTER TABLE calls_nodes ADD CONSTRAINT calls_nodes_pk PRIMARY KEY (id);
ALTER TABLE calls_nodes ADD CONSTRAINT calls_nodes_capacity_check CHECK (capacity > 0);
-- Only the embedded SFU, which runs in the API server, has no key.
ALTER TABLE calls_nodes ADD CONSTRAINT calls_nodes_key_check CHECK (embedded = (key_hash IS NULL));
ALTER TABLE calls_nodes
    ADD CONSTRAINT calls_nodes_address_check
        CHECK (
            (kind = 'sfu' AND url IS NOT NULL AND turn_urls = '{}')
            OR (kind = 'turn' AND url IS NULL AND turn_urls <> '{}')
        );
CREATE UNIQUE INDEX IF NOT EXISTS calls_nodes_name_unique ON calls_nodes(name) WHERE NOT embedded;
CREATE UNIQUE INDEX IF NOT EXISTS calls_nodes_embedded_unique ON calls_nodes(embedded) WHERE embedded;
CREATE UNIQUE INDEX IF NOT EXISTS calls_nodes_key_hash_unique ON calls_nodes(key_hash);
CREATE UNIQUE INDEX IF NOT EXISTS calls_nodes_next_key_hash_unique ON calls_nodes(next_key_hash);

CREATE TYPE call_key_kind AS ENUM (
    'room',
    'turn'
);

-- The keys of the room tokens (Ed25519) and of the TURN credentials. The
-- newest of a kind is the current one; valid_until is set on the older ones
-- once every node holds the new one.
CREATE TABLE IF NOT EXISTS calls_keys
(
    id          TEXT          NOT NULL,
    kind        call_key_kind NOT NULL,
    secret      TEXT          NOT NULL,
    public      BYTEA         NULL,
    created_at  TIMESTAMPTZ   NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    valid_until TIMESTAMPTZ   NULL
);

ALTER TABLE calls_keys ADD CONSTRAINT calls_keys_pk PRIMARY KEY (id);
ALTER TABLE calls_keys ADD CONSTRAINT calls_keys_public_check CHECK ((kind = 'room') = (public IS NOT NULL));
CREATE INDEX IF NOT EXISTS calls_keys_kind_index ON calls_keys(kind, created_at DESC);

-- The SFU that carries a call. None once it was deleted.
ALTER TABLE chats_calls ADD COLUMN IF NOT EXISTS node UUID NULL;
ALTER TABLE chats_calls
    ADD CONSTRAINT chats_calls_node_fk
        FOREIGN KEY (node) REFERENCES calls_nodes(id)
            ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS chats_calls_node_ongoing_index ON chats_calls(node)
    WHERE ended_at IS NULL AND node IS NOT NULL;

ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'call_node';
ALTER TYPE admin_log_subject_type ADD VALUE IF NOT EXISTS 'call_key';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS chats_calls_node_ongoing_index;
ALTER TABLE chats_calls DROP CONSTRAINT IF EXISTS chats_calls_node_fk;
ALTER TABLE chats_calls DROP COLUMN IF EXISTS node;
DROP TABLE IF EXISTS calls_keys;
DROP TABLE IF EXISTS calls_nodes;
DROP TYPE IF EXISTS call_key_kind;
DROP TYPE IF EXISTS call_node_state;
DROP TYPE IF EXISTS call_node_kind;

DELETE FROM admin_logs WHERE subject_type IN ('call_node', 'call_key');

ALTER TYPE admin_log_subject_type RENAME TO admin_log_subject_type_old;

CREATE TYPE admin_log_subject_type AS ENUM (
    'setting',
    'user',
    'workspace',
    'workspace_admin',
    'chat',
    'workspace_members',
    'project',
    'workspace_group',
    'integration',
    'workspace_domain',
    'workspace_sso_connection',
    'project_group'
);

ALTER TABLE admin_logs
    ALTER COLUMN subject_type TYPE admin_log_subject_type
    USING subject_type::TEXT::admin_log_subject_type;

DROP TYPE admin_log_subject_type_old;

-- +goose StatementEnd
