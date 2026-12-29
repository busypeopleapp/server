-- +goose Up
--
-- Opens again the direct chats left read-only while both people are active
-- members of the workspace. A direct chat is `closed` only while one of
-- the pair is gone, but nothing opened again those of an integration's bot
-- when its integration was removed, then added again.
--
-- The pair is read from `direct_key`: once a member's data is erased, the
-- other one is alone in `chats_members`, and the chat must stay closed.
--
-- Each chat gets the `chat.updated` change the server writes when it opens
-- one, so clients catch up with it.
--
WITH reopened AS (
    UPDATE chats SET state = 'open', last_seq = last_seq + 1, updated_at = NOW()
    WHERE kind = 'direct' AND state = 'closed'
      AND NOT EXISTS (
          SELECT 1 FROM UNNEST(STRING_TO_ARRAY(direct_key, ':')) AS pair(id)
          WHERE NOT EXISTS (
              SELECT 1 FROM chats_members cm
              JOIN users_workspaces uw ON uw."user" = cm."user" AND uw.workspace = cm.workspace AND uw.active
              WHERE cm.workspace = chats.workspace AND cm.chat = chats.id AND cm."user" = pair.id::UUID
          )
      )
    RETURNING *
)
INSERT INTO chats_events (workspace, chat, seq, "type", "data")
SELECT
    r.workspace,
    r.id,
    r.last_seq,
    'chat.updated',
    JSONB_BUILD_OBJECT(
        'kind', r.kind,
        'visibility', r.visibility,
        'state', r.state,
        'members_can_invite', r.members_can_invite,
        'is_default', r.is_default,
        'members', (
            SELECT JSONB_AGG(cm."user") FROM chats_members cm
            WHERE cm.workspace = r.workspace AND cm.chat = r.id
        )
    )
FROM reopened r;

-- +goose Down
--
-- Nothing to undo: these chats should have been open.
--
SELECT 1;
