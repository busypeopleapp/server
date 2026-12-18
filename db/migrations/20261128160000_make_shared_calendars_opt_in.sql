-- +goose Up
-- +goose StatementBegin

-- Shared calendars become opt-in (internal/pkg/calendars/README.md): a
-- member lists the ones they subscribed to (a calendars_prefs row) and
-- those they manage. Every active member is subscribed to the shared
-- calendars of their workspace, which they all listed until now, so nobody
-- loses one.
INSERT INTO calendars_prefs (workspace, calendar, "user")
SELECT c.workspace, c.id, uw."user"
FROM calendars c
JOIN users_workspaces uw ON uw.workspace = c.workspace AND uw.active
WHERE c.kind = 'shared'
ON CONFLICT (workspace, calendar, "user") DO NOTHING;

-- A description, shown with the calendar (a meeting room's capacity...).
ALTER TABLE calendars ADD COLUMN IF NOT EXISTS description TEXT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE calendars DROP COLUMN IF EXISTS description;
-- +goose StatementEnd
