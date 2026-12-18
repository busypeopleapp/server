-- +goose Up
-- +goose StatementBegin

-- An invitation opens a page, or a call for as long as it goes on
-- (internal/pkg/guests/README.md).
ALTER TABLE guests_invitations ALTER COLUMN document DROP NOT NULL;
ALTER TABLE guests_invitations ADD COLUMN IF NOT EXISTS "call" UUID NULL;

ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_call_fk
        FOREIGN KEY (workspace, "call") REFERENCES chats_calls(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_target_check CHECK (NUM_NONNULLS(document, "call") = 1);

-- One invitation per address and call.
CREATE UNIQUE INDEX IF NOT EXISTS guests_invitations_call_unique ON guests_invitations(workspace, "call", email);

-- The devices of guests in calls, next to those of members
-- (`chats_calls_participants`). `name` is the one the guest had then. They
-- go with the guest, after the retention.
CREATE TABLE IF NOT EXISTS chats_calls_guests
(
    workspace UUID        NOT NULL,
    "call"    UUID        NOT NULL,
    guest     UUID        NOT NULL,
    name      TEXT        NOT NULL,
    device    TEXT        NOT NULL,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    left_at   TIMESTAMPTZ NULL
);

ALTER TABLE chats_calls_guests
    ADD CONSTRAINT chats_calls_guests_pk PRIMARY KEY (workspace, "call", guest, device, joined_at);

ALTER TABLE chats_calls_guests
    ADD CONSTRAINT chats_calls_guests_call_fk
        FOREIGN KEY (workspace, "call") REFERENCES chats_calls(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE chats_calls_guests
    ADD CONSTRAINT chats_calls_guests_guest_fk
        FOREIGN KEY (workspace, guest) REFERENCES guests(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS chats_calls_guests_guest_index ON chats_calls_guests(workspace, guest);
CREATE INDEX IF NOT EXISTS chats_calls_guests_present_index ON chats_calls_guests(workspace, "call")
    WHERE left_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS chats_calls_guests;
DELETE FROM guests_invitations WHERE document IS NULL;
ALTER TABLE guests_invitations DROP CONSTRAINT IF EXISTS guests_invitations_target_check;
ALTER TABLE guests_invitations DROP COLUMN IF EXISTS "call";
ALTER TABLE guests_invitations ALTER COLUMN document SET NOT NULL;
-- +goose StatementEnd
