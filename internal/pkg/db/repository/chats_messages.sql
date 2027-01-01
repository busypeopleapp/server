--
-- Chat messages (`chats_messages`), their edit history
-- (`chats_messages_edits`) and thread followers (`chats_threads_followers`).
-- See internal/pkg/chats/README.md.
--

-- name: InsertChatMessage :one
INSERT INTO chats_messages (
    workspace, id, chat, seq, author, kind, body, mentions, mention_channel, mention_here, payload,
    thread_root, reply_to, via_app, via_app_name
)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(id)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(seq)::BIGINT,
    sqlc.narg(author)::UUID,
    sqlc.arg(kind)::chat_message_kind,
    sqlc.narg(body)::TEXT,
    sqlc.arg(mentions)::UUID[],
    sqlc.arg(mention_channel)::BOOLEAN,
    sqlc.arg(mention_here)::BOOLEAN,
    sqlc.narg(payload)::JSONB,
    sqlc.narg(thread_root)::UUID,
    sqlc.narg(reply_to)::UUID,
    sqlc.narg(via_app)::UUID,
    sqlc.narg(via_app_name)::TEXT
)
RETURNING *;

-- name: SelectChatMessage :one
SELECT * FROM chats_messages WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectChatMessageForUpdate :one
SELECT * FROM chats_messages
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
FOR UPDATE;

-- name: SelectChatTimelineBefore :many
--
-- The main timeline (thread replies left out) before `before`, newest
-- first.
--
SELECT * FROM chats_messages
WHERE workspace = sqlc.arg(workspace)::UUID
  AND chat = sqlc.arg(chat)::UUID
  AND thread_root IS NULL
  AND seq < sqlc.arg(before)::BIGINT
ORDER BY seq DESC
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectChatTimelineAfter :many
--
-- The main timeline (thread replies left out) after `after`, oldest first.
--
SELECT * FROM chats_messages
WHERE workspace = sqlc.arg(workspace)::UUID
  AND chat = sqlc.arg(chat)::UUID
  AND thread_root IS NULL
  AND seq > sqlc.arg(after)::BIGINT
ORDER BY seq
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectChatThreadReplies :many
--
-- The replies of a thread after `after`, oldest first.
--
SELECT * FROM chats_messages
WHERE workspace = sqlc.arg(workspace)::UUID
  AND thread_root = sqlc.arg(root)::UUID
  AND seq > sqlc.arg(after)::BIGINT
ORDER BY seq
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: UpdateChatMessageBody :one
UPDATE chats_messages SET
    body            = sqlc.arg(body)::TEXT,
    mentions        = sqlc.arg(mentions)::UUID[],
    mention_channel = sqlc.arg(mention_channel)::BOOLEAN,
    mention_here    = sqlc.arg(mention_here)::BOOLEAN,
    payload         = sqlc.narg(payload)::JSONB,
    edited_at       = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: MarkChatMessageDeleted :one
--
-- Turns a message into a tombstone. Its content stays for data governance;
-- members no longer see it.
--
UPDATE chats_messages SET deleted_at = NOW(), deleted_by = sqlc.narg(deleted_by)::UUID
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: DeleteChatMessageReactions :exec
--
-- Removes the reactions of a deleted message. Its attachments stay, for
-- data governance.
--
DELETE FROM chats_messages_reactions
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID;

-- name: AddChatThreadReply :exec
UPDATE chats_messages SET
    thread_replies_count = thread_replies_count + 1,
    thread_last_reply_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: TouchChatLastMessage :exec
--
-- Counts a new message and moves the chat up its members' lists; members
-- who hid it see it again.
--
WITH shown AS (
    UPDATE chats_members SET hidden = FALSE
    WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(id)::UUID AND hidden
)
UPDATE chats SET last_message_at = NOW(), messages_count = messages_count + 1
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: SelectChatMembersAmong :many
--
-- The users of `users` who are members of a chat.
--
SELECT "user" FROM chats_members
WHERE workspace = sqlc.arg(workspace)::UUID
  AND chat = sqlc.arg(chat)::UUID
  AND "user" = ANY(sqlc.arg(users)::UUID[]);

-- Edit history ---------------------------------------------------------------

-- name: InsertChatMessageEdit :exec
--
-- Stores the version a message had before an edit, as the next version.
-- The message row is locked by the caller.
--
INSERT INTO chats_messages_edits (workspace, message, version, body, mentions, payload, files, edited_by)
SELECT
    sqlc.arg(workspace)::UUID,
    sqlc.arg(message)::UUID,
    COALESCE(MAX(e.version), 0) + 1,
    sqlc.narg(body)::TEXT,
    sqlc.arg(mentions)::UUID[],
    sqlc.narg(payload)::JSONB,
    sqlc.arg(files)::JSONB,
    sqlc.narg(edited_by)::UUID
FROM chats_messages_edits e
WHERE e.workspace = sqlc.arg(workspace)::UUID AND e.message = sqlc.arg(message)::UUID;

-- name: SelectChatMessageEdits :many
SELECT * FROM chats_messages_edits
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID
ORDER BY version;

-- Thread followers -----------------------------------------------------------

-- name: InsertChatThreadFollowers :exec
INSERT INTO chats_threads_followers (workspace, chat, root, "user")
SELECT sqlc.arg(workspace)::UUID, sqlc.arg(chat)::UUID, sqlc.arg(root)::UUID, u
FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
ON CONFLICT (workspace, root, "user") DO NOTHING;

-- Attachments ----------------------------------------------------------------

-- name: SelectChatFilesForAttach :many
SELECT id, workspace, chat, chat_message, removed_at, uploader, status, mime_type, size_bytes
FROM files
WHERE id = ANY(sqlc.arg(ids)::UUID[]);

-- name: AttachChatFiles :execrows
--
-- Attaches ready files the user registered for the chat to a message:
-- unattached ones, and those an edit took out of this very message. Returns
-- how many were attached: fewer than asked means another message took one
-- meanwhile.
--
UPDATE files SET
    chat_message = sqlc.arg(message)::UUID,
    removed_at   = NULL
WHERE workspace = sqlc.arg(workspace)::UUID
  AND chat = sqlc.arg(chat)::UUID
  AND id = ANY(sqlc.arg(ids)::UUID[])
  AND (chat_message IS NULL OR (chat_message = sqlc.arg(message)::UUID AND removed_at IS NOT NULL))
  AND status = 'ready'
  AND uploader = sqlc.arg(uploader)::UUID;

-- name: InsertChatMessageFiles :exec
INSERT INTO chats_messages_files (workspace, message, file, position)
SELECT sqlc.arg(workspace)::UUID, sqlc.arg(message)::UUID, t.file, (t.ord - 1)::SMALLINT
FROM UNNEST(sqlc.arg(files)::UUID[]) WITH ORDINALITY AS t(file, ord);

-- name: DeleteChatMessageFiles :exec
--
-- Takes every attachment out of a message, before its new ones are put in.
--
DELETE FROM chats_messages_files
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID;

-- name: MarkChatFilesRemoved :exec
--
-- Marks the files an edit took out of a message.
--
UPDATE files SET removed_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::UUID[]) AND chat_message = sqlc.arg(message)::UUID;

-- name: SelectChatMessagesFiles :many
--
-- The attachments of messages, in their order.
--
SELECT mf.message, f.id, f.name, f.mime_type, f.size_bytes, f.width, f.height
FROM chats_messages_files mf
JOIN files f ON f.id = mf.file
WHERE mf.workspace = sqlc.arg(workspace)::UUID AND mf.message = ANY(sqlc.arg(messages)::UUID[])
ORDER BY mf.message, mf.position;

-- name: SelectChatFileIDs :many
--
-- Every file registered for a chat, attached or not.
--
SELECT id FROM files WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID;

-- name: SelectOrphanChatFiles :many
--
-- Files of chats that no longer exist, left behind when removing them after
-- the chat deletion failed. Up to @max_rows per sweep.
--
SELECT f.id FROM files f
WHERE f.chat IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM chats c WHERE c.workspace = f.workspace AND c.id = f.chat)
LIMIT sqlc.arg(max_rows)::INTEGER;
