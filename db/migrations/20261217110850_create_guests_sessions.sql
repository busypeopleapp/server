-- +goose Up
-- +goose StatementBegin

-- The people invited by email to open something in a workspace, once per
-- address (internal/pkg/guests/README.md). `name` is the one they gave.
CREATE TABLE IF NOT EXISTS guests
(
    workspace  UUID        NOT NULL,
    id         UUID        NOT NULL DEFAULT uuidv7(),
    email      TEXT        NOT NULL,
    name       TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE guests ADD CONSTRAINT guests_pk PRIMARY KEY (workspace, id);

ALTER TABLE guests ADD CONSTRAINT guests_email_check CHECK (email = LOWER(email));

ALTER TABLE guests
    ADD CONSTRAINT guests_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE UNIQUE INDEX IF NOT EXISTS guests_email_unique ON guests(workspace, email);

INSERT INTO guests (workspace, email) SELECT DISTINCT workspace, email FROM guests_invitations;

-- A guest stays as long as an invitation names them.
ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_guest_fk
        FOREIGN KEY (workspace, email) REFERENCES guests(workspace, email)
            ON UPDATE CASCADE ON DELETE NO ACTION;

CREATE INDEX IF NOT EXISTS guests_invitations_guest_index ON guests_invitations(workspace, email);

-- The last one-time code mailed to a guest, and how many were on `day`
-- (UTC). Only a hash of the code and of the link it was asked with is
-- kept; null once used.
CREATE TABLE IF NOT EXISTS guests_codes
(
    workspace  UUID        NOT NULL,
    guest      UUID        NOT NULL,
    code_hash  BYTEA       NULL,
    attempts   INTEGER     NOT NULL DEFAULT 0,
    sent_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    day        DATE        NOT NULL,
    sent       INTEGER     NOT NULL DEFAULT 1
);

ALTER TABLE guests_codes ADD CONSTRAINT guests_codes_pk PRIMARY KEY (workspace, guest);

ALTER TABLE guests_codes
    ADD CONSTRAINT guests_codes_guest_fk
        FOREIGN KEY (workspace, guest) REFERENCES guests(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- The browsers where a guest gave a code. Only the SHA-256 of the token is
-- kept.
CREATE TABLE IF NOT EXISTS guests_sessions
(
    workspace  UUID        NOT NULL,
    id         UUID        NOT NULL DEFAULT uuidv7(),
    guest      UUID        NOT NULL,
    token_hash BYTEA       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL
);

ALTER TABLE guests_sessions ADD CONSTRAINT guests_sessions_pk PRIMARY KEY (workspace, id);

ALTER TABLE guests_sessions
    ADD CONSTRAINT guests_sessions_guest_fk
        FOREIGN KEY (workspace, guest) REFERENCES guests(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE UNIQUE INDEX IF NOT EXISTS guests_sessions_token_unique ON guests_sessions(token_hash);
CREATE INDEX IF NOT EXISTS guests_sessions_guest_index ON guests_sessions(workspace, guest);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS guests_sessions;
DROP TABLE IF EXISTS guests_codes;
DROP INDEX IF EXISTS guests_invitations_guest_index;
ALTER TABLE guests_invitations DROP CONSTRAINT IF EXISTS guests_invitations_guest_fk;
DROP TABLE IF EXISTS guests;
-- +goose StatementEnd
