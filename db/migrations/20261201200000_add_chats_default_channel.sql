-- +goose Up
-- +goose StatementBegin
-- Every workspace has one default channel, "General" (internal/pkg/chats):
-- public, every member of the workspace in it, never left, removed, hidden,
-- archived, closed nor deleted. It can be renamed.
ALTER TABLE chats ADD COLUMN IF NOT EXISTS is_default BOOLEAN NOT NULL DEFAULT FALSE;

CREATE UNIQUE INDEX IF NOT EXISTS chats_default_unique ON chats (workspace) WHERE is_default;

ALTER TABLE chats
    ADD CONSTRAINT chats_default_check CHECK (NOT is_default OR (kind = 'channel' AND visibility = 'public'));

-- A workspace's channel already named "general" (public or closed, the
-- oldest) becomes its default channel, open and public.
UPDATE chats c SET is_default = TRUE, visibility = 'public', state = 'open', updated_at = NOW()
FROM (
    SELECT DISTINCT ON (workspace) workspace, id FROM chats
    WHERE kind = 'channel' AND visibility <> 'private' AND LOWER(name) = 'general'
    ORDER BY workspace, created_at, id
) g
WHERE c.workspace = g.workspace AND c.id = g.id;

-- Other workspaces get one; "General (default)" when a private channel holds
-- the name.
INSERT INTO chats (workspace, kind, visibility, name, is_default)
SELECT w.id, 'channel', 'public',
       CASE WHEN EXISTS (SELECT 1 FROM chats c
                         WHERE c.workspace = w.id AND c.kind = 'channel' AND LOWER(c.name) = 'general')
            THEN 'General (default)' ELSE 'General' END,
       TRUE
FROM workspaces w
WHERE NOT EXISTS (SELECT 1 FROM chats c WHERE c.workspace = w.id AND c.is_default);

-- Every active member is in it, read up to now.
INSERT INTO chats_members (workspace, chat, "user", role, last_read_seq)
SELECT c.workspace, c.id, uw."user", 'member', c.last_seq
FROM chats c
JOIN users_workspaces uw ON uw.workspace = c.workspace AND uw.active
WHERE c.is_default
ON CONFLICT (workspace, chat, "user") DO NOTHING;

UPDATE chats_members m SET hidden = FALSE
FROM chats c
WHERE c.workspace = m.workspace AND c.id = m.chat AND c.is_default AND m.hidden;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE chats DROP CONSTRAINT IF EXISTS chats_default_check;
DROP INDEX IF EXISTS chats_default_unique;
ALTER TABLE chats DROP COLUMN IF EXISTS is_default;
-- +goose StatementEnd
