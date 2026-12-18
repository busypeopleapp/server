--
-- Email notifications of chats (`chats_email_prefs`). See
-- internal/pkg/chats/README.md.
--

-- name: SelectChatEmailPref :one
SELECT * FROM chats_email_prefs WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: UpsertChatEmailMode :one
INSERT INTO chats_email_prefs (workspace, "user", mode)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(mode)::chat_email_mode)
ON CONFLICT (workspace, "user") DO UPDATE SET mode = EXCLUDED.mode
RETURNING *;

-- name: MarkChatEmailed :exec
--
-- Records an email sent to a user, and that messages up to `until` were
-- considered: none of them is emailed again.
--
INSERT INTO chats_email_prefs (workspace, "user", last_emailed_at, emailed_until)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(now)::TIMESTAMPTZ, sqlc.arg(until)::TIMESTAMPTZ)
ON CONFLICT (workspace, "user") DO UPDATE SET
    last_emailed_at = EXCLUDED.last_emailed_at,
    emailed_until   = EXCLUDED.emailed_until;

-- name: SelectChatEmailItems :many
--
-- The messages to email, for every user due an email, the most recent
-- `max_per_user` each, with how many there are. A message is emailed when
-- it is unread, by someone else, in a chat that is neither private, muted
-- nor set to `none`, and is:
--   - in a direct chat or a group (chat notify `all`), or mentions the
--     user or @channel, on the main timeline;
--   - a reply in a thread the user follows (notify `all`, or mentioning
--     them).
-- Users choose `batched` (messages older than `cutoff`, no email since
-- `batched_before`) or `daily` (up to `now`, no email since
-- `daily_before`);
-- `off` users get none, nor do the integrations' bots (they read no
-- email). Messages already considered (`emailed_until`), or
-- older than `since` for a user never emailed, are left out. `from_id`, the
-- lowest UUIDv7 of the oldest date looked at, skips older partitions.
--
SELECT workspace, "user", mode, chat, chat_kind, chat_name, message, author, body, thread_root, created_at, total
FROM (
    SELECT
        mb.workspace,
        mb."user",
        COALESCE(p.mode, 'batched')::chat_email_mode AS mode,
        cm.chat,
        c.kind AS chat_kind,
        c.name AS chat_name,
        cm.id AS message,
        cm.author,
        cm.body,
        cm.thread_root,
        cm.created_at,
        ROW_NUMBER() OVER (PARTITION BY mb.workspace, mb."user" ORDER BY cm.created_at DESC, cm.id DESC) AS rank,
        COUNT(1) OVER (PARTITION BY mb.workspace, mb."user") AS total
    FROM chats_messages cm
    JOIN chats c ON c.workspace = cm.workspace AND c.id = cm.chat
    JOIN chats_members mb ON mb.workspace = cm.workspace AND mb.chat = cm.chat
    JOIN users u ON u.id = mb."user" AND u.kind = 'person'
    LEFT JOIN chats_email_prefs p ON p.workspace = mb.workspace AND p."user" = mb."user"
    LEFT JOIN chats_threads_followers f
        ON cm.thread_root IS NOT NULL AND f.workspace = cm.workspace AND f.root = cm.thread_root AND f."user" = mb."user"
    WHERE cm.id >= sqlc.arg(from_id)::UUID
      AND cm.kind = 'text'
      AND cm.deleted_at IS NULL
      AND cm.author IS NOT NULL
      AND cm.author <> mb."user"
      AND c.visibility <> 'private'
      AND mb.notify <> 'none'
      AND NOT (mb.muted AND (mb.muted_until IS NULL OR mb.muted_until > sqlc.arg(now)::TIMESTAMPTZ))
      AND COALESCE(p.mode, 'batched') <> 'off'
      AND cm.created_at > COALESCE(p.emailed_until, sqlc.arg(since)::TIMESTAMPTZ)
      AND cm.created_at <= CASE WHEN p.mode = 'daily' THEN sqlc.arg(now)::TIMESTAMPTZ ELSE sqlc.arg(cutoff)::TIMESTAMPTZ END
      AND (p.last_emailed_at IS NULL OR p.last_emailed_at <= CASE
          WHEN p.mode = 'daily' THEN sqlc.arg(daily_before)::TIMESTAMPTZ
          ELSE sqlc.arg(batched_before)::TIMESTAMPTZ
      END)
      AND (
          (cm.thread_root IS NULL AND cm.seq > mb.last_read_seq AND (
              mb."user" = ANY(cm.mentions) OR cm.mention_channel
              OR (c.kind IN ('direct', 'group') AND mb.notify = 'all')
          ))
          OR (cm.thread_root IS NOT NULL AND f."user" IS NOT NULL AND cm.seq > f.last_read_seq AND (
              mb.notify = 'all' OR mb."user" = ANY(cm.mentions) OR cm.mention_channel
          ))
      )
) items
WHERE rank <= sqlc.arg(max_per_user)::INTEGER
ORDER BY workspace, "user", created_at DESC, message DESC;
