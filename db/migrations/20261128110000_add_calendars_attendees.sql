-- +goose Up
-- +goose StatementBegin

-- Invitations (internal/pkg/calendars/README.md). The organizer of an event
-- (its creator) invites members of the workspace; each answers. A row
-- without `occurrence` makes the user an attendee of the event, with their
-- answer to all of it; a row with one is their answer to that occurrence of
-- the series. `hidden` takes the invitation out of the attendee's calendar
-- (they declined by removing it).
CREATE TYPE calendar_answer AS ENUM ('needs_action', 'accepted', 'tentative', 'declined');

CREATE TABLE IF NOT EXISTS calendars_attendees
(
    workspace   UUID            NOT NULL,
    event       UUID            NOT NULL,
    "user"      UUID            NOT NULL,
    occurrence  TIMESTAMPTZ     NULL,
    answer      calendar_answer NOT NULL DEFAULT 'needs_action',
    comment     TEXT            NOT NULL DEFAULT '',
    hidden      BOOLEAN         NOT NULL DEFAULT FALSE,
    answered_at TIMESTAMPTZ     NULL,
    created_at  TIMESTAMPTZ     NOT NULL DEFAULT NOW()
);

ALTER TABLE calendars_attendees
    ADD CONSTRAINT calendars_attendees_event_fk
        FOREIGN KEY (workspace, event) REFERENCES calendars_events(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_attendees
    ADD CONSTRAINT calendars_attendees_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- One attendance per user and event, one answer per occurrence.
CREATE UNIQUE INDEX IF NOT EXISTS calendars_attendees_unique
    ON calendars_attendees(workspace, event, "user") WHERE occurrence IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS calendars_attendees_occurrence_unique
    ON calendars_attendees(workspace, event, "user", occurrence) WHERE occurrence IS NOT NULL;

-- A user's invitations.
CREATE INDEX IF NOT EXISTS calendars_attendees_user_index
    ON calendars_attendees(workspace, "user") WHERE occurrence IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS calendars_attendees;
DROP TYPE IF EXISTS calendar_answer;
-- +goose StatementEnd
