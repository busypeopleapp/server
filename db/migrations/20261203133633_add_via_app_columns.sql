-- +goose Up
-- +goose StatementBegin

-- The AI app (an OAuth client of the MCP server) a content was written
-- with, acting as a member. See internal/pkg/viaapp/README.md.
--
-- `*_via_app_name` is the app's name when the content was written: set
-- means the content came from an app, and it outlives the app. `*_via_app`
-- is the app's client, NULL once the client is deleted (ON DELETE SET
-- NULL, as oauth_calls). `created_*` marks what created a row, `updated_*`
-- its last change (cleared by a change a member makes in BusyPeople), the
-- others each history row. The partial indexes serve the client deletion
-- (and the filters to come).

ALTER TABLE tasks ADD COLUMN created_via_app UUID NULL;
ALTER TABLE tasks ADD COLUMN created_via_app_name TEXT NULL;
ALTER TABLE tasks ADD COLUMN updated_via_app UUID NULL;
ALTER TABLE tasks ADD COLUMN updated_via_app_name TEXT NULL;
ALTER TABLE tasks
    ADD CONSTRAINT tasks_created_via_app_fk
        FOREIGN KEY (created_via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE tasks
    ADD CONSTRAINT tasks_updated_via_app_fk
        FOREIGN KEY (updated_via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS tasks_created_via_app_index ON tasks (created_via_app) WHERE created_via_app IS NOT NULL;
CREATE INDEX IF NOT EXISTS tasks_updated_via_app_index ON tasks (updated_via_app) WHERE updated_via_app IS NOT NULL;

ALTER TABLE projects_activities ADD COLUMN via_app UUID NULL;
ALTER TABLE projects_activities ADD COLUMN via_app_name TEXT NULL;
ALTER TABLE projects_activities
    ADD CONSTRAINT projects_activities_via_app_fk
        FOREIGN KEY (via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS projects_activities_via_app_index
    ON projects_activities (via_app) WHERE via_app IS NOT NULL;

ALTER TABLE documents ADD COLUMN created_via_app UUID NULL;
ALTER TABLE documents ADD COLUMN created_via_app_name TEXT NULL;
ALTER TABLE documents ADD COLUMN updated_via_app UUID NULL;
ALTER TABLE documents ADD COLUMN updated_via_app_name TEXT NULL;
ALTER TABLE documents
    ADD CONSTRAINT documents_created_via_app_fk
        FOREIGN KEY (created_via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE documents
    ADD CONSTRAINT documents_updated_via_app_fk
        FOREIGN KEY (updated_via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_created_via_app_index
    ON documents (created_via_app) WHERE created_via_app IS NOT NULL;
CREATE INDEX IF NOT EXISTS documents_updated_via_app_index
    ON documents (updated_via_app) WHERE updated_via_app IS NOT NULL;

ALTER TABLE documents_versions ADD COLUMN via_app UUID NULL;
ALTER TABLE documents_versions ADD COLUMN via_app_name TEXT NULL;
ALTER TABLE documents_versions
    ADD CONSTRAINT documents_versions_via_app_fk
        FOREIGN KEY (via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_versions_via_app_index
    ON documents_versions (via_app) WHERE via_app IS NOT NULL;

ALTER TABLE documents_blocks ADD COLUMN via_app UUID NULL;
ALTER TABLE documents_blocks ADD COLUMN via_app_name TEXT NULL;
ALTER TABLE documents_blocks
    ADD CONSTRAINT documents_blocks_via_app_fk
        FOREIGN KEY (via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS documents_blocks_via_app_index
    ON documents_blocks (via_app) WHERE via_app IS NOT NULL;

ALTER TABLE chats_messages ADD COLUMN via_app UUID NULL;
ALTER TABLE chats_messages ADD COLUMN via_app_name TEXT NULL;
ALTER TABLE chats_messages
    ADD CONSTRAINT chats_messages_via_app_fk
        FOREIGN KEY (via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS chats_messages_via_app_index
    ON chats_messages (via_app) WHERE via_app IS NOT NULL;

ALTER TABLE calendars_events ADD COLUMN created_via_app UUID NULL;
ALTER TABLE calendars_events ADD COLUMN created_via_app_name TEXT NULL;
ALTER TABLE calendars_events ADD COLUMN updated_via_app UUID NULL;
ALTER TABLE calendars_events ADD COLUMN updated_via_app_name TEXT NULL;
ALTER TABLE calendars_events
    ADD CONSTRAINT calendars_events_created_via_app_fk
        FOREIGN KEY (created_via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE calendars_events
    ADD CONSTRAINT calendars_events_updated_via_app_fk
        FOREIGN KEY (updated_via_app) REFERENCES oauth_clients(id) ON UPDATE CASCADE ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS calendars_events_created_via_app_index
    ON calendars_events (created_via_app) WHERE created_via_app IS NOT NULL;
CREATE INDEX IF NOT EXISTS calendars_events_updated_via_app_index
    ON calendars_events (updated_via_app) WHERE updated_via_app IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE calendars_events
    DROP COLUMN IF EXISTS created_via_app, DROP COLUMN IF EXISTS created_via_app_name,
    DROP COLUMN IF EXISTS updated_via_app, DROP COLUMN IF EXISTS updated_via_app_name;
ALTER TABLE chats_messages DROP COLUMN IF EXISTS via_app, DROP COLUMN IF EXISTS via_app_name;
ALTER TABLE documents_blocks DROP COLUMN IF EXISTS via_app, DROP COLUMN IF EXISTS via_app_name;
ALTER TABLE documents_versions DROP COLUMN IF EXISTS via_app, DROP COLUMN IF EXISTS via_app_name;
ALTER TABLE documents
    DROP COLUMN IF EXISTS created_via_app, DROP COLUMN IF EXISTS created_via_app_name,
    DROP COLUMN IF EXISTS updated_via_app, DROP COLUMN IF EXISTS updated_via_app_name;
ALTER TABLE projects_activities DROP COLUMN IF EXISTS via_app, DROP COLUMN IF EXISTS via_app_name;
ALTER TABLE tasks
    DROP COLUMN IF EXISTS created_via_app, DROP COLUMN IF EXISTS created_via_app_name,
    DROP COLUMN IF EXISTS updated_via_app, DROP COLUMN IF EXISTS updated_via_app_name;
-- +goose StatementEnd
