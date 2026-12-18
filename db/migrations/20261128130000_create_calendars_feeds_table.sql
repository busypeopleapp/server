-- +goose Up
-- +goose StatementBegin

-- Calendar feeds (internal/pkg/calendars/README.md): the secret .ics URL a
-- member subscribes to from a calendar app, one per member and calendar,
-- or project calendar. Only the SHA-256 of the token is kept: it is shown
-- once, and creating the feed again replaces it. A fetch reads the
-- calendar as the member would, so losing access ends the feed.
CREATE TABLE IF NOT EXISTS calendars_feeds
(
    workspace    UUID        NOT NULL,
    id           UUID        NOT NULL DEFAULT uuidv7(),
    "user"       UUID        NOT NULL,
    calendar     UUID        NULL,
    project      UUID        NULL,
    token_hash   BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ NULL
);

ALTER TABLE calendars_feeds ADD CONSTRAINT calendars_feeds_pk PRIMARY KEY (workspace, id);

ALTER TABLE calendars_feeds
    ADD CONSTRAINT calendars_feeds_target_check CHECK ((calendar IS NULL) <> (project IS NULL));

ALTER TABLE calendars_feeds
    ADD CONSTRAINT calendars_feeds_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_feeds
    ADD CONSTRAINT calendars_feeds_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_feeds
    ADD CONSTRAINT calendars_feeds_calendar_fk
        FOREIGN KEY (workspace, calendar) REFERENCES calendars(workspace, id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE calendars_feeds
    ADD CONSTRAINT calendars_feeds_project_fk
        FOREIGN KEY (project) REFERENCES projects(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE UNIQUE INDEX IF NOT EXISTS calendars_feeds_token_unique ON calendars_feeds(token_hash);
CREATE UNIQUE INDEX IF NOT EXISTS calendars_feeds_calendar_unique
    ON calendars_feeds(workspace, "user", calendar) WHERE calendar IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS calendars_feeds_project_unique
    ON calendars_feeds(workspace, "user", project) WHERE project IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS calendars_feeds;
-- +goose StatementEnd
