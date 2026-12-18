--
-- Chat reactions (`chats_messages_reactions`), read positions, unread
-- counts and message quota. See internal/pkg/chats/README.md.
--

-- name: InsertChatReaction :execrows
INSERT INTO chats_messages_reactions (workspace, message, "user", emoji)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(message)::UUID, sqlc.arg(user_id)::UUID, sqlc.arg(emoji)::TEXT)
ON CONFLICT (workspace, message, "user", emoji) DO NOTHING;

-- name: DeleteChatReaction :execrows
DELETE FROM chats_messages_reactions
WHERE workspace = sqlc.arg(workspace)::UUID
  AND message = sqlc.arg(message)::UUID
  AND "user" = sqlc.arg(user_id)::UUID
  AND emoji = sqlc.arg(emoji)::TEXT;

-- name: DeleteWorkspaceChatEmojiReactions :many
--
-- Removes every reaction of a workspace's messages with an emoji (a
-- deleted custom emoji), and returns them with their message's chat and
-- thread, by chat: the chats are then locked in that order.
--
WITH removed AS (
    DELETE FROM chats_messages_reactions r
    WHERE r.workspace = sqlc.arg(workspace)::UUID AND r.emoji = sqlc.arg(emoji)::TEXT
    RETURNING r.message, r."user"
)
SELECT m.chat, removed.message, removed."user" AS user_id, m.thread_root, (m.deleted_at IS NOT NULL)::BOOLEAN AS message_deleted
FROM removed
JOIN chats_messages m ON m.workspace = sqlc.arg(workspace)::UUID AND m.id = removed.message
ORDER BY m.chat, removed.message, removed."user";

-- name: SelectChatMessageEmojis :one
--
-- The number of distinct emoji on a message, and whether `emoji` is one.
--
SELECT
    COUNT(DISTINCT emoji) AS emojis,
    COALESCE(BOOL_OR(emoji = sqlc.arg(emoji)::TEXT), FALSE)::BOOLEAN AS present
FROM chats_messages_reactions
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID;

-- name: SelectChatReactions :many
--
-- The reactions of messages: who reacted with each emoji, emoji in the
-- order they were first used.
--
SELECT message, emoji, ARRAY_AGG("user" ORDER BY created_at)::UUID[] AS users
FROM chats_messages_reactions
WHERE workspace = sqlc.arg(workspace)::UUID AND message = ANY(sqlc.arg(messages)::UUID[])
GROUP BY message, emoji
ORDER BY message, MIN(created_at), emoji;

-- Read positions -------------------------------------------------------------

-- name: UpdateChatMemberRead :one
--
-- Moves a member's read position forward, never past the chat's last
-- change. Returns the new position; no row when not a member.
--
UPDATE chats_members m SET last_read_seq = GREATEST(
    m.last_read_seq,
    LEAST(sqlc.arg(seq)::BIGINT, (SELECT c.last_seq FROM chats c WHERE c.workspace = m.workspace AND c.id = m.chat))
)
WHERE m.workspace = sqlc.arg(workspace)::UUID AND m.chat = sqlc.arg(chat)::UUID AND m."user" = sqlc.arg(user_id)::UUID
RETURNING m.last_read_seq;

-- name: UpdateChatThreadRead :one
--
-- Moves a thread follower's read position forward, never past the chat's
-- last change. No row when the user does not follow the thread.
--
UPDATE chats_threads_followers f SET last_read_seq = GREATEST(
    f.last_read_seq,
    LEAST(sqlc.arg(seq)::BIGINT, (SELECT c.last_seq FROM chats c WHERE c.workspace = f.workspace AND c.id = f.chat))
)
WHERE f.workspace = sqlc.arg(workspace)::UUID
  AND f.chat = sqlc.arg(chat)::UUID
  AND f.root = sqlc.arg(root)::UUID
  AND f."user" = sqlc.arg(user_id)::UUID
RETURNING f.last_read_seq;

-- name: SelectChatsSync :many
--
-- For each chat of a user: its last change, the user's read position and
-- unread counts, each counted up to 100 (shown as "99+"). Unread messages
-- and mentions are on the main timeline, by others, neither system nor
-- deleted; threads are the followed threads with unread replies, and
-- unread_thread the root of the one with the latest unread reply (NULL
-- without any). Private chats are left out unless `with_private`.
-- For a private chat, `devices` digests its members and their active
-- encryption devices: it changes when a member joins or leaves, or adds or
-- revokes a device (empty for other chats).
--
SELECT
    c.id,
    c.last_seq,
    m.last_read_seq,
    (
        SELECT COUNT(1) FROM (
            SELECT 1 FROM chats_messages cm
            WHERE cm.workspace = c.workspace AND cm.chat = c.id AND cm.thread_root IS NULL
              AND cm.seq > m.last_read_seq AND cm.kind <> 'system' AND cm.deleted_at IS NULL
              AND cm.author IS DISTINCT FROM m."user"
            LIMIT 100
        ) u
    )::INTEGER AS unread,
    (
        SELECT COUNT(1) FROM (
            SELECT 1 FROM chats_messages cm
            WHERE cm.workspace = c.workspace AND cm.chat = c.id AND cm.thread_root IS NULL
              AND cm.seq > m.last_read_seq AND cm.kind <> 'system' AND cm.deleted_at IS NULL
              AND cm.author IS DISTINCT FROM m."user"
              AND (m."user" = ANY(cm.mentions) OR cm.mention_channel OR cm.mention_here)
            LIMIT 100
        ) u
    )::INTEGER AS mentions,
    (
        SELECT COUNT(1) FROM (
            SELECT 1 FROM chats_threads_followers f
            WHERE f.workspace = c.workspace AND f.chat = c.id AND f."user" = m."user"
              AND EXISTS (
                  SELECT 1 FROM chats_messages r
                  WHERE r.workspace = f.workspace AND r.thread_root = f.root AND r.seq > f.last_read_seq
                    AND r.deleted_at IS NULL AND r.author IS DISTINCT FROM f."user"
              )
            LIMIT 100
        ) u
    )::INTEGER AS threads,
    ut.root AS unread_thread,
    COALESCE(CASE WHEN c.visibility = 'private' THEN (
        SELECT MD5(STRING_AGG(pm."user"::TEXT || ':' || COALESCE(d.id::TEXT, ''), ',' ORDER BY pm."user", d.id))
        FROM chats_members pm
        LEFT JOIN e2ee_devices d ON d."user" = pm."user" AND d.revoked_at IS NULL
        WHERE pm.workspace = c.workspace AND pm.chat = c.id
    ) END, '')::TEXT AS devices
FROM chats_members m
JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
LEFT JOIN chats_threads_followers ut
    ON ut.workspace = m.workspace AND ut.chat = c.id AND ut."user" = m."user"
   AND ut.root = (
       SELECT f.root FROM chats_threads_followers f
       JOIN LATERAL (
           SELECT MAX(r.seq) AS seq FROM chats_messages r
           WHERE r.workspace = f.workspace AND r.thread_root = f.root AND r.seq > f.last_read_seq
             AND r.deleted_at IS NULL AND r.author IS DISTINCT FROM f."user"
       ) last ON last.seq IS NOT NULL
       WHERE f.workspace = c.workspace AND f.chat = c.id AND f."user" = m."user"
       ORDER BY last.seq DESC, f.root DESC
       LIMIT 1
   )
WHERE m.workspace = sqlc.arg(workspace)::UUID AND m."user" = sqlc.arg(user_id)::UUID
  AND (sqlc.arg(with_private)::BOOLEAN OR c.visibility <> 'private')
ORDER BY COALESCE(c.last_message_at, c.created_at) DESC, c.id DESC;

-- Quota ----------------------------------------------------------------------

-- name: SumWorkspaceChatMessages :one
SELECT COALESCE(SUM(messages_count), 0)::BIGINT AS messages FROM chats WHERE workspace = sqlc.arg(workspace)::UUID;

-- name: SelectChatThreadsUnread :many
--
-- For the threads among `roots` a user follows, the replies by others
-- after their read position (not deleted), up to 100 each.
--
SELECT f.root, (
    SELECT COUNT(1) FROM (
        SELECT 1 FROM chats_messages r
        WHERE r.workspace = f.workspace AND r.thread_root = f.root AND r.seq > f.last_read_seq
          AND r.deleted_at IS NULL AND r.author IS DISTINCT FROM f."user"
        LIMIT 100
    ) u
)::INTEGER AS unread
FROM chats_threads_followers f
WHERE f.workspace = sqlc.arg(workspace)::UUID AND f."user" = sqlc.arg(user_id)::UUID
  AND f.root = ANY(sqlc.arg(roots)::UUID[]);

-- name: CountUnreadMentions :one
--
-- How many unread mentions a user has across the chats of a workspace, as
-- SelectChatsSync counts each chat's (up to 100 a chat), muted chats left
-- out, and private ones unless @with_private.
--
SELECT COALESCE(SUM((
    SELECT COUNT(1) FROM (
        SELECT 1 FROM chats_messages cm
        WHERE cm.workspace = c.workspace AND cm.chat = c.id AND cm.thread_root IS NULL
          AND cm.seq > m.last_read_seq AND cm.kind <> 'system' AND cm.deleted_at IS NULL
          AND cm.author IS DISTINCT FROM m."user"
          AND (m."user" = ANY(cm.mentions) OR cm.mention_channel OR cm.mention_here)
        LIMIT 100
    ) u
)), 0)::BIGINT AS mentions
FROM chats_members m
JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
WHERE m.workspace = sqlc.arg(workspace)::UUID AND m."user" = sqlc.arg(user_id)::UUID
  AND (sqlc.arg(with_private)::BOOLEAN OR c.visibility <> 'private')
  AND NOT (m.muted AND (m.muted_until IS NULL OR m.muted_until > NOW()));
