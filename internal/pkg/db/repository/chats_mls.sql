--
-- Private chats: the MLS delivery service (`chats_mls_commits`,
-- `chats_mls_welcomes`), pending members and encrypted messages. See
-- internal/pkg/chats/README.md
--

-- name: InsertPendingChatMembers :many
--
-- Adds members to a private chat, pending until their devices join the MLS
-- group. Returns the users actually added.
--
INSERT INTO chats_members (workspace, chat, "user", role, mls_pending)
SELECT sqlc.arg(workspace)::UUID, sqlc.arg(chat)::UUID, u, sqlc.arg(role)::chat_member_role, TRUE
FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
ON CONFLICT (workspace, chat, "user") DO NOTHING
RETURNING "user";

-- name: ConfirmChatMembers :many
--
-- Members whose devices joined the MLS group are no longer pending.
-- Returns the users confirmed.
--
UPDATE chats_members SET mls_pending = FALSE
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID
  AND "user" = ANY(sqlc.arg(users)::UUID[]) AND mls_pending
RETURNING "user";

-- name: AdvanceChatMLSEpoch :one
--
-- Moves a private chat's group to the next epoch, if it is at `epoch` of
-- `generation`. No row otherwise: another commit or a restart came first.
--
UPDATE chats SET mls_epoch = mls_epoch + 1
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
  AND mls_generation = sqlc.arg(generation)::BIGINT AND mls_epoch = sqlc.arg(epoch)::BIGINT
RETURNING mls_epoch;

-- name: RestartChatMLSGroup :one
--
-- Starts a new generation of a private chat's MLS group, at epoch 0 as a
-- new chat, and drops the commits and welcomes of the previous one.
-- Returns the new generation.
--
WITH dropped_commits AS (
    DELETE FROM chats_mls_commits
    WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(id)::UUID
), dropped_welcomes AS (
    DELETE FROM chats_mls_welcomes
    WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(id)::UUID
)
UPDATE chats SET mls_generation = mls_generation + 1, mls_epoch = 0
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND visibility = 'private'
RETURNING mls_generation;

-- name: CountChatMLSMembers :one
--
-- The members of a private chat, and the active ones among them (not
-- pending): those whose clients can add devices to its MLS group.
--
SELECT
    COUNT(*)::BIGINT AS members,
    (COUNT(*) FILTER (WHERE NOT mls_pending))::BIGINT AS active
FROM chats_members
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID;

-- name: InsertChatMLSCommit :exec
INSERT INTO chats_mls_commits (workspace, chat, generation, epoch, "commit", sender, sender_device)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(generation)::BIGINT,
    sqlc.arg(epoch)::BIGINT,
    sqlc.arg(mls_commit)::BYTEA,
    sqlc.narg(sender)::UUID,
    sqlc.narg(sender_device)::UUID
);

-- name: SelectChatMLSCommits :many
--
-- The commits of a private chat's group generation from `from_epoch` on,
-- oldest first.
--
SELECT * FROM chats_mls_commits
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID
  AND generation = sqlc.arg(generation)::BIGINT AND epoch >= sqlc.arg(from_epoch)::BIGINT
ORDER BY epoch
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: InsertChatMLSWelcome :exec
INSERT INTO chats_mls_welcomes (workspace, chat, device, generation, epoch, welcome)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(device)::UUID,
    sqlc.arg(generation)::BIGINT,
    sqlc.arg(epoch)::BIGINT,
    sqlc.arg(welcome)::BYTEA
);

-- name: SelectDeviceMLSWelcomes :many
--
-- The welcomes waiting for a device in a workspace, oldest first.
--
SELECT * FROM chats_mls_welcomes
WHERE workspace = sqlc.arg(workspace)::UUID AND device = sqlc.arg(device)::UUID
ORDER BY id
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: DeleteChatMLSWelcome :execrows
DELETE FROM chats_mls_welcomes
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND device = sqlc.arg(device)::UUID;

-- name: DeleteChatMLSUserWelcomes :exec
--
-- Drops the welcomes of a user's devices in a chat: they left, or their
-- identity changed.
--
DELETE FROM chats_mls_welcomes w
USING e2ee_devices d
WHERE w.workspace = sqlc.arg(workspace)::UUID AND w.chat = sqlc.arg(chat)::UUID
  AND d.id = w.device AND d."user" = sqlc.arg(user_id)::UUID;

-- name: DeleteDeviceMLSWelcomes :exec
--
-- Drops the welcomes of a revoked device, in every workspace.
--
DELETE FROM chats_mls_welcomes WHERE device = sqlc.arg(device)::UUID;

-- name: MarkChatMemberPending :exec
--
-- A member of a private chat whose identity changed is a request again,
-- until an admin's client adds their new devices.
--
UPDATE chats_members SET mls_pending = TRUE
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: SelectUserPrivateChats :many
--
-- The private chats of a user, in every workspace.
--
SELECT c.workspace, c.id FROM chats_members m
JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
WHERE m."user" = sqlc.arg(user_id)::UUID AND c.visibility = 'private';

-- Encrypted messages ---------------------------------------------------------

-- name: InsertEncryptedChatMessage :one
INSERT INTO chats_messages (
    workspace, id, chat, seq, author, kind, mentions, ciphertext, epoch, mls_generation, thread_root, reply_to
)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(id)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(seq)::BIGINT,
    sqlc.narg(author)::UUID,
    'encrypted',
    '{}',
    sqlc.arg(ciphertext)::BYTEA,
    sqlc.arg(epoch)::BIGINT,
    sqlc.arg(generation)::BIGINT,
    sqlc.narg(thread_root)::UUID,
    sqlc.narg(reply_to)::UUID
)
RETURNING *;

-- name: InsertEncryptedChatMessageEdit :exec
--
-- Stores the ciphertext an encrypted message had before an edit, with the
-- MLS generation and epoch whose keys open it.
--
INSERT INTO chats_messages_edits (workspace, message, version, ciphertext, epoch, mls_generation, edited_by)
SELECT
    sqlc.arg(workspace)::UUID,
    sqlc.arg(message)::UUID,
    COALESCE(MAX(e.version), 0) + 1,
    sqlc.arg(ciphertext)::BYTEA,
    sqlc.narg(epoch)::BIGINT,
    sqlc.narg(generation)::BIGINT,
    sqlc.narg(edited_by)::UUID
FROM chats_messages_edits e
WHERE e.workspace = sqlc.arg(workspace)::UUID AND e.message = sqlc.arg(message)::UUID;

-- name: UpdateChatMessageCiphertext :one
UPDATE chats_messages
SET ciphertext = sqlc.arg(ciphertext)::BYTEA, epoch = sqlc.arg(epoch)::BIGINT,
    mls_generation = sqlc.arg(generation)::BIGINT, edited_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: SelectStuckPrivateChats :many
--
-- Private chats whose MLS group is stuck: members left, none active, and
-- past epoch 0, so not waiting for a pending member to found it. They
-- predate generations, or lost their members outside the chats (a user
-- deleted).
--
SELECT c.* FROM chats c
WHERE c.visibility = 'private' AND c.mls_epoch > 0
  AND EXISTS (SELECT 1 FROM chats_members m WHERE m.workspace = c.workspace AND m.chat = c.id)
  AND NOT EXISTS (
      SELECT 1 FROM chats_members m WHERE m.workspace = c.workspace AND m.chat = c.id AND NOT m.mls_pending
  )
ORDER BY c.workspace, c.id;
