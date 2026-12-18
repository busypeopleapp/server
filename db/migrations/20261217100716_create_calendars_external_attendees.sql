-- +goose Up
-- +goose StatementBegin

-- People without an account in the workspace, invited to an event by email
-- (internal/pkg/calendars/README.md), with their one answer to all of it.
-- `event` is NULL once the event is deleted, or the invitation withdrawn:
-- the row stays, for the links already sent to say it is cancelled, with
-- the `title` last mailed. `asked_again` tells their answer was cleared by
-- a change of the event's time.
CREATE TABLE IF NOT EXISTS calendars_external_attendees
(
    workspace    UUID            NOT NULL,
    id           UUID            NOT NULL DEFAULT uuidv7(),
    event        UUID            NULL,
    email        TEXT            NOT NULL,
    title        TEXT            NOT NULL,
    answer       calendar_answer NOT NULL DEFAULT 'needs_action',
    comment      TEXT            NOT NULL DEFAULT '',
    asked_again  BOOLEAN         NOT NULL DEFAULT FALSE,
    answered_at  TIMESTAMPTZ     NULL,
    cancelled_at TIMESTAMPTZ     NULL,
    created_at   TIMESTAMPTZ     NOT NULL DEFAULT NOW()
);

ALTER TABLE calendars_external_attendees
    ADD CONSTRAINT calendars_external_attendees_pk PRIMARY KEY (workspace, id);

ALTER TABLE calendars_external_attendees
    ADD CONSTRAINT calendars_external_attendees_email_check CHECK (email = LOWER(email));

ALTER TABLE calendars_external_attendees
    ADD CONSTRAINT calendars_external_attendees_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_external_attendees
    ADD CONSTRAINT calendars_external_attendees_event_fk
        FOREIGN KEY (workspace, event) REFERENCES calendars_events(workspace, id)
            ON UPDATE CASCADE ON DELETE SET NULL (event);

-- One invitation per address and event.
CREATE UNIQUE INDEX IF NOT EXISTS calendars_external_attendees_unique
    ON calendars_external_attendees(workspace, event, email) WHERE event IS NOT NULL;

-- The links of the mails sent to them: each mail has its own, and all of
-- them work. Only the SHA-256 of their tokens is kept.
CREATE TABLE IF NOT EXISTS calendars_external_links
(
    token_hash BYTEA       NOT NULL,
    workspace  UUID        NOT NULL,
    attendee   UUID        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE calendars_external_links
    ADD CONSTRAINT calendars_external_links_pk PRIMARY KEY (token_hash);

ALTER TABLE calendars_external_links
    ADD CONSTRAINT calendars_external_links_attendee_fk
        FOREIGN KEY (workspace, attendee) REFERENCES calendars_external_attendees(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS calendars_external_links_attendee_index
    ON calendars_external_links(workspace, attendee);

-- How many people outside the workspace each member invited by email on a
-- day (UTC), for the sending limits (internal/pkg/guests/README.md).
CREATE TABLE IF NOT EXISTS guests_invitations_sent
(
    workspace UUID    NOT NULL,
    day       DATE    NOT NULL,
    "user"    UUID    NOT NULL,
    sent      INTEGER NOT NULL DEFAULT 0
);

ALTER TABLE guests_invitations_sent
    ADD CONSTRAINT guests_invitations_sent_pk PRIMARY KEY (workspace, day, "user");

ALTER TABLE guests_invitations_sent
    ADD CONSTRAINT guests_invitations_sent_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE guests_invitations_sent
    ADD CONSTRAINT guests_invitations_sent_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS guests_invitations_sent;
DROP TABLE IF EXISTS calendars_external_links;
DROP TABLE IF EXISTS calendars_external_attendees;
-- +goose StatementEnd
