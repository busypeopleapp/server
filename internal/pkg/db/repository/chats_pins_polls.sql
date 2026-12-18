--
-- Pins (`chats_pins`) and polls (`chats_polls`, `chats_polls_votes`). See
-- internal/pkg/chats/README.md
--

-- name: InsertChatPin :execrows
INSERT INTO chats_pins (workspace, chat, message, pinned_by)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(chat)::UUID, sqlc.arg(message)::UUID, sqlc.narg(pinned_by)::UUID)
ON CONFLICT (workspace, chat, message) DO NOTHING;

-- name: DeleteChatPin :execrows
DELETE FROM chats_pins
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND message = sqlc.arg(message)::UUID;

-- name: CountChatPins :one
SELECT COUNT(1) FROM chats_pins WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID;

-- name: SelectChatPinnedMessages :many
--
-- The pinned messages of a chat, most recently pinned first.
--
SELECT sqlc.embed(cm), p.pinned_by, p.pinned_at
FROM chats_pins p
JOIN chats_messages cm ON cm.workspace = p.workspace AND cm.id = p.message
WHERE p.workspace = sqlc.arg(workspace)::UUID AND p.chat = sqlc.arg(chat)::UUID
ORDER BY p.pinned_at DESC, p.message DESC;

-- name: SelectChatPinnedAmong :many
--
-- The messages of `messages` that are pinned.
--
SELECT message FROM chats_pins
WHERE workspace = sqlc.arg(workspace)::UUID AND message = ANY(sqlc.arg(messages)::UUID[]);

-- Polls ----------------------------------------------------------------------

-- name: InsertChatPoll :exec
INSERT INTO chats_polls (workspace, message, chat, options, multiple, anonymous, open_options, closes_at)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(message)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(options)::TEXT[],
    sqlc.arg(multiple)::BOOLEAN,
    sqlc.arg(anonymous)::BOOLEAN,
    sqlc.arg(open_options)::BOOLEAN,
    sqlc.narg(closes_at)::TIMESTAMPTZ
);

-- name: SelectChatPoll :one
SELECT * FROM chats_polls WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID;

-- name: SelectChatPolls :many
SELECT * FROM chats_polls WHERE workspace = sqlc.arg(workspace)::UUID AND message = ANY(sqlc.arg(messages)::UUID[]);

-- name: AddChatPollOption :one
--
-- Appends an option to an open poll that takes new ones, unless it is
-- already there or the poll has `max_options`. Concurrent additions wait
-- on the row and see each other's options.
--
UPDATE chats_polls SET options = options || sqlc.arg(option)::TEXT
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID
  AND open_options
  AND closed_at IS NULL AND (closes_at IS NULL OR closes_at > NOW())
  AND NOT (sqlc.arg(option)::TEXT = ANY(options))
  AND cardinality(options) < sqlc.arg(max_options)::INTEGER
RETURNING *;

-- name: CloseChatPoll :one
UPDATE chats_polls SET closed_at = NOW(), closed_by = sqlc.narg(closed_by)::UUID
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID AND closed_at IS NULL
RETURNING *;

-- name: DeleteChatPollVotes :exec
--
-- Retracts a user's votes on a poll.
--
DELETE FROM chats_polls_votes
WHERE workspace = sqlc.arg(workspace)::UUID AND message = sqlc.arg(message)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: InsertChatPollVotes :exec
INSERT INTO chats_polls_votes (workspace, message, "user", option)
SELECT sqlc.arg(workspace)::UUID, sqlc.arg(message)::UUID, sqlc.arg(user_id)::UUID, o
FROM UNNEST(sqlc.arg(options)::SMALLINT[]) AS o;

-- name: SelectChatPollsVotes :many
--
-- The votes of polls, by option, earliest first.
--
SELECT message, option, ARRAY_AGG("user" ORDER BY voted_at, "user")::UUID[] AS users
FROM chats_polls_votes
WHERE workspace = sqlc.arg(workspace)::UUID AND message = ANY(sqlc.arg(messages)::UUID[])
GROUP BY message, option;
