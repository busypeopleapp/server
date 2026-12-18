-- +goose Up
-- +goose StatementBegin

-- Calendars (internal/pkg/calendars/README.md). A personal calendar is its
-- owner's; a shared one (a meeting room...) the workspace's, managed by its
-- admins. Others see a public calendar's events, and only when a private
-- one is busy. Project calendars are not stored: they are built from the
-- projects' milestones, sprints and tasks.
CREATE TYPE calendar_kind AS ENUM ('personal', 'shared');
CREATE TYPE calendar_visibility AS ENUM ('public', 'private');
CREATE TYPE calendar_event_status AS ENUM ('confirmed', 'tentative', 'cancelled');

-- `name` is NULL for a default calendar never renamed: it reads as the
-- translated "Default". Each user has one default calendar per workspace,
-- which cannot be deleted.
CREATE TABLE IF NOT EXISTS calendars
(
    workspace        UUID                NOT NULL,
    id               UUID                NOT NULL DEFAULT uuidv7(),
    kind             calendar_kind       NOT NULL,
    owner            UUID                NULL,
    name             TEXT                NULL,
    color            TEXT                NULL,
    is_default       BOOLEAN             NOT NULL DEFAULT FALSE,
    visibility       calendar_visibility NOT NULL,
    members_can_edit BOOLEAN             NOT NULL DEFAULT FALSE,
    no_overlap       BOOLEAN             NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ         NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ         NOT NULL DEFAULT NOW()
);

ALTER TABLE calendars ADD CONSTRAINT calendars_pk PRIMARY KEY (workspace, id);

ALTER TABLE calendars
    ADD CONSTRAINT calendars_owner_check CHECK ((kind = 'personal') = (owner IS NOT NULL));
ALTER TABLE calendars
    ADD CONSTRAINT calendars_default_check CHECK (NOT is_default OR kind = 'personal');
ALTER TABLE calendars
    ADD CONSTRAINT calendars_name_check CHECK (name IS NOT NULL OR is_default);
ALTER TABLE calendars
    ADD CONSTRAINT calendars_shared_options_check
        CHECK (kind = 'shared' OR (NOT members_can_edit AND NOT no_overlap));

ALTER TABLE calendars
    ADD CONSTRAINT calendars_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars
    ADD CONSTRAINT calendars_owner_fk
        FOREIGN KEY (owner) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- A user's calendars, their default one, and a workspace's shared ones.
CREATE INDEX IF NOT EXISTS calendars_owner_index ON calendars(workspace, owner) WHERE owner IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS calendars_default_unique ON calendars(workspace, owner) WHERE is_default;
CREATE INDEX IF NOT EXISTS calendars_shared_index ON calendars(workspace) WHERE kind = 'shared';

-- Events. A repeating event keeps its rule (`rrule`, RFC 5545, expanded in
-- `time_zone` from `starts_at`) and the occurrences it skips (`exdates`);
-- an occurrence changed on its own is a row of its own, its `parent` the
-- series and its `recurrence_id` the occurrence's original start.
-- `last_ends_at` is when the event's last occurrence ends, NULL for a
-- series without end: what a date range reads. `meeting` and `call_url`
-- are kept for later (a BusyPeople meeting, an external call link).
CREATE TABLE IF NOT EXISTS calendars_events
(
    workspace     UUID                  NOT NULL,
    id            UUID                  NOT NULL DEFAULT uuidv7(),
    calendar      UUID                  NOT NULL,
    uid           TEXT                  NOT NULL,
    parent        UUID                  NULL,
    recurrence_id TIMESTAMPTZ           NULL,
    starts_at     TIMESTAMPTZ           NOT NULL,
    ends_at       TIMESTAMPTZ           NOT NULL,
    last_ends_at  TIMESTAMPTZ           NULL,
    time_zone     TEXT                  NOT NULL,
    all_day       BOOLEAN               NOT NULL DEFAULT FALSE,
    busy          BOOLEAN               NOT NULL DEFAULT TRUE,
    private       BOOLEAN               NOT NULL DEFAULT FALSE,
    status        calendar_event_status NOT NULL DEFAULT 'confirmed',
    rrule         TEXT                  NULL,
    exdates       TIMESTAMPTZ[]         NOT NULL DEFAULT '{}',
    title         TEXT                  NOT NULL,
    description   TEXT                  NOT NULL DEFAULT '',
    location      TEXT                  NOT NULL DEFAULT '',
    meeting       TEXT                  NULL,
    call_url      TEXT                  NULL,
    revision      INTEGER               NOT NULL DEFAULT 0,
    created_by    UUID                  NULL,
    created_at    TIMESTAMPTZ           NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ           NOT NULL DEFAULT NOW()
);

ALTER TABLE calendars_events ADD CONSTRAINT calendars_events_pk PRIMARY KEY (workspace, id);

ALTER TABLE calendars_events ADD CONSTRAINT calendars_events_range_check CHECK (ends_at >= starts_at);
ALTER TABLE calendars_events
    ADD CONSTRAINT calendars_events_override_check
        CHECK ((parent IS NULL) = (recurrence_id IS NULL) AND (parent IS NULL OR rrule IS NULL));

ALTER TABLE calendars_events
    ADD CONSTRAINT calendars_events_calendar_fk
        FOREIGN KEY (workspace, calendar) REFERENCES calendars(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_events
    ADD CONSTRAINT calendars_events_parent_fk
        FOREIGN KEY (workspace, parent) REFERENCES calendars_events(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_events
    ADD CONSTRAINT calendars_events_created_by_fk
        FOREIGN KEY (created_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- A calendar's events by date, a series' changed occurrences.
CREATE INDEX IF NOT EXISTS calendars_events_range_index
    ON calendars_events(workspace, calendar, starts_at) WHERE parent IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS calendars_events_override_unique
    ON calendars_events(workspace, parent, recurrence_id) WHERE parent IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS calendars_events_uid_unique
    ON calendars_events(workspace, calendar, uid) WHERE parent IS NULL;

-- A user's view of a calendar that is not theirs: shown in their list
-- (a row exists), hidden, its color. Shared calendars are always listed.
CREATE TABLE IF NOT EXISTS calendars_prefs
(
    workspace UUID    NOT NULL,
    calendar  UUID    NOT NULL,
    "user"    UUID    NOT NULL,
    hidden    BOOLEAN NOT NULL DEFAULT FALSE,
    color     TEXT    NULL
);

ALTER TABLE calendars_prefs ADD CONSTRAINT calendars_prefs_pk PRIMARY KEY (workspace, calendar, "user");

ALTER TABLE calendars_prefs
    ADD CONSTRAINT calendars_prefs_calendar_fk
        FOREIGN KEY (workspace, calendar) REFERENCES calendars(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_prefs
    ADD CONSTRAINT calendars_prefs_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS calendars_prefs_user_index ON calendars_prefs(workspace, "user");

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS calendars_prefs;
DROP TABLE IF EXISTS calendars_events;
DROP TABLE IF EXISTS calendars;
DROP TYPE IF EXISTS calendar_event_status;
DROP TYPE IF EXISTS calendar_visibility;
DROP TYPE IF EXISTS calendar_kind;
-- +goose StatementEnd
