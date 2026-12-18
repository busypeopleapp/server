--
-- Message search. See internal/pkg/chats/README.md, and the
-- chats_message_search function: searches call it with the same arguments
-- as its index.
--

-- name: SearchChatMessages :many
--
-- Messages matching `query` (a tsquery in the 'simple' configuration) in
-- the chats a user is a member of and in every public channel of the
-- workspace (but those the user is banned from), private chats left out
-- (direct chats and groups always are). Archived topics, whose task was
-- deleted, are searched only when `chat` names them. Optional filters: a
-- chat, an author, an id range (UUIDv7 bounds of a date range, which also
-- skip whole monthly partitions). Newest first, or most relevant first,
-- with their chat's name and kind. One row more than `max_rows` tells
-- another page follows.
--
SELECT sqlc.embed(cm), c.name AS chat_name, c.kind AS chat_kind
FROM chats_messages cm
JOIN chats c ON c.workspace = cm.workspace AND c.id = cm.chat
LEFT JOIN chats_members mb ON mb.workspace = cm.workspace AND mb.chat = cm.chat AND mb."user" = sqlc.arg(user_id)::UUID
WHERE cm.workspace = sqlc.arg(workspace)::UUID
  AND (
      mb."user" IS NOT NULL
      OR (
          c.kind = 'channel' AND c.visibility = 'public'
          AND NOT EXISTS (
              SELECT 1 FROM chats_bans b
              WHERE b.workspace = cm.workspace AND b.chat = cm.chat AND b."user" = sqlc.arg(user_id)::UUID
          )
      )
  )
  AND chats_message_search(cm.kind, cm.body, cm.deleted_at)
      @@ to_tsquery('simple'::REGCONFIG, chats_search_text(sqlc.arg(query)::TEXT))
  AND c.visibility <> 'private'
  AND (sqlc.narg(chat)::UUID IS NULL OR cm.chat = sqlc.narg(chat)::UUID)
  AND (sqlc.narg(chat)::UUID IS NOT NULL OR c.kind <> 'topic' OR c.state <> 'archived')
  AND (sqlc.narg(author)::UUID IS NULL OR cm.author = sqlc.narg(author)::UUID)
  AND (sqlc.narg(from_id)::UUID IS NULL OR cm.id >= sqlc.narg(from_id)::UUID)
  AND (sqlc.narg(to_id)::UUID IS NULL OR cm.id < sqlc.narg(to_id)::UUID)
ORDER BY
    CASE WHEN sqlc.arg(by_relevance)::BOOLEAN THEN ts_rank(
        chats_message_search(cm.kind, cm.body, cm.deleted_at),
        to_tsquery('simple'::REGCONFIG, chats_search_text(sqlc.arg(query)::TEXT))
    ) END DESC,
    cm.id DESC
LIMIT sqlc.arg(max_rows)::INTEGER OFFSET sqlc.arg(skip_rows)::INTEGER;
