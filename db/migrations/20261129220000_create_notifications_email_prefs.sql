-- +goose Up
-- +goose StatementBegin
-- How a member is told by email about their unread notifications in a
-- workspace: `daily` (default, at `daily_time` in their time zone),
-- `batched` (at most `batched_per_day` emails a day) or `off`, and when
-- they last were, which spaces the emails out.
CREATE TYPE notification_email_mode AS ENUM ('batched', 'daily', 'off');

CREATE TABLE IF NOT EXISTS notifications_email_prefs
(
    workspace       UUID                    NOT NULL,
    "user"          UUID                    NOT NULL,
    mode            notification_email_mode NOT NULL DEFAULT 'daily',
    daily_time      TIME                    NOT NULL DEFAULT '08:00',
    batched_per_day SMALLINT                NOT NULL DEFAULT 4,
    last_emailed_at TIMESTAMPTZ             NULL
);

ALTER TABLE notifications_email_prefs
    ADD CONSTRAINT notifications_email_prefs_batched_per_day_check CHECK (batched_per_day BETWEEN 1 AND 24);

ALTER TABLE notifications_email_prefs ADD CONSTRAINT notifications_email_prefs_pk PRIMARY KEY (workspace, "user");

ALTER TABLE notifications_email_prefs
    ADD CONSTRAINT notifications_email_prefs_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE notifications_email_prefs
    ADD CONSTRAINT notifications_email_prefs_user_fk
        FOREIGN KEY ("user") REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE;

-- The notifications not emailed yet.
CREATE INDEX IF NOT EXISTS notifications_to_email_index ON notifications(created_at)
    WHERE read_at IS NULL AND emailed_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS notifications_to_email_index;
DROP TABLE IF EXISTS notifications_email_prefs;
DROP TYPE IF EXISTS notification_email_mode;
-- +goose StatementEnd
