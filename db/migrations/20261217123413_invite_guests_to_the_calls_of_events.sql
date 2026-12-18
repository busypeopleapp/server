-- +goose Up
-- +goose StatementBegin

-- Whether someone invited to an event by email may join its call: the
-- organizer's choice, NULL without one (internal/pkg/calendars/README.md).
ALTER TABLE calendars_external_attendees ADD COLUMN IF NOT EXISTS can_join_call BOOLEAN NULL;

-- An invitation may also open the calls of an event, or of each occurrence
-- of a series (internal/pkg/guests/README.md). Without a foreign key: the
-- invitation stays after the event, until the retention, as those to pages
-- and calls do once over.
ALTER TABLE guests_invitations ADD COLUMN IF NOT EXISTS event UUID NULL;

ALTER TABLE guests_invitations DROP CONSTRAINT IF EXISTS guests_invitations_target_check;
ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_target_check CHECK (NUM_NONNULLS(document, "call", event) = 1);

-- One invitation per address and event.
CREATE UNIQUE INDEX IF NOT EXISTS guests_invitations_event_unique ON guests_invitations(workspace, event, email);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM guests_invitations WHERE event IS NOT NULL;
ALTER TABLE guests_invitations DROP CONSTRAINT IF EXISTS guests_invitations_target_check;
ALTER TABLE guests_invitations DROP COLUMN IF EXISTS event;
ALTER TABLE guests_invitations
    ADD CONSTRAINT guests_invitations_target_check CHECK (NUM_NONNULLS(document, "call") = 1);
ALTER TABLE calendars_external_attendees DROP COLUMN IF EXISTS can_join_call;
-- +goose StatementEnd
