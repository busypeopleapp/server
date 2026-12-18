-- +goose Up
-- +goose StatementBegin

-- More links to the calls of an event, for someone invited to them who
-- already has one: each calendar file sent has its own, as only the SHA-256
-- of the former ones is kept, and they all work
-- (internal/pkg/guests/README.md).
CREATE TABLE IF NOT EXISTS guests_invitations_links
(
    token_hash BYTEA       NOT NULL,
    workspace  UUID        NOT NULL,
    invitation UUID        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE guests_invitations_links
    ADD CONSTRAINT guests_invitations_links_pk PRIMARY KEY (token_hash);

ALTER TABLE guests_invitations_links
    ADD CONSTRAINT guests_invitations_links_invitation_fk
        FOREIGN KEY (workspace, invitation) REFERENCES guests_invitations(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS guests_invitations_links_invitation_index
    ON guests_invitations_links(workspace, invitation);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS guests_invitations_links;
-- +goose StatementEnd
