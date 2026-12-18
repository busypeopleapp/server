-- +goose Up
-- +goose StatementBegin

-- People without an account in the workspace, invited by email to open a
-- page (internal/pkg/guests/README.md). Inviting an address to a page
-- again renews its row: the token of the link, of which only the SHA-256
-- is kept, the expiry and who invites. `opened_at` is when they first came
-- in, `name` the name they gave then.
CREATE TABLE IF NOT EXISTS guests_invitations
(
    workspace   UUID        NOT NULL,
    id          UUID        NOT NULL DEFAULT uuidv7(),
    email       TEXT        NOT NULL,
    name        TEXT        NOT NULL DEFAULT '',
    document    UUID        NOT NULL,
    can_approve BOOLEAN     NOT NULL DEFAULT TRUE,
    token_hash  BYTEA       NOT NULL,
    invited_by  UUID        NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at  TIMESTAMPTZ NOT NULL,
    opened_at   TIMESTAMPTZ NULL,
    revoked_at  TIMESTAMPTZ NULL
);

ALTER TABLE guests_invitations ADD CONSTRAINT guests_invitations_pk PRIMARY KEY (workspace, id);

ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_email_check CHECK (email = LOWER(email));

ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_document_fk
        FOREIGN KEY (document) REFERENCES documents(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_invited_by_fk
        FOREIGN KEY (invited_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- One invitation per address and page.
CREATE UNIQUE INDEX IF NOT EXISTS guests_invitations_document_unique ON guests_invitations(document, email);
CREATE UNIQUE INDEX IF NOT EXISTS guests_invitations_token_unique ON guests_invitations(token_hash);
CREATE INDEX IF NOT EXISTS guests_invitations_invited_by_index ON guests_invitations(invited_by);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS guests_invitations;
-- +goose StatementEnd
