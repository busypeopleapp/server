--
-- Chats (`chats`), their members (`chats_members`), bans (`chats_bans`)
-- and change log (`chats_events`). See internal/pkg/chats/README.md.
--

-- name: InsertChat :one
--
-- A private chat starts at MLS epoch 0.
--
INSERT INTO chats (workspace, kind, visibility, name, description, created_by, direct_key, members_can_invite, mls_epoch)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(kind)::chat_kind,
    sqlc.arg(visibility)::chat_visibility,
    sqlc.narg(name)::TEXT,
    sqlc.narg(description)::TEXT,
    sqlc.narg(created_by)::UUID,
    sqlc.narg(direct_key)::TEXT,
    sqlc.arg(members_can_invite)::BOOLEAN,
    CASE WHEN sqlc.arg(visibility)::chat_visibility = 'private' THEN 0 END
)
RETURNING *;

-- name: InsertDirectChat :one
--
-- Creates the direct chat of a pair, or nothing when it exists (no row).
-- Direct chats are private (end-to-end encrypted): their MLS group starts
-- at epoch 0.
--
INSERT INTO chats (workspace, kind, visibility, created_by, direct_key, mls_epoch)
VALUES (sqlc.arg(workspace)::UUID, 'direct', 'private', sqlc.narg(created_by)::UUID, sqlc.arg(direct_key)::TEXT, 0)
ON CONFLICT (workspace, direct_key) WHERE direct_key IS NOT NULL DO NOTHING
RETURNING *;

-- name: InsertBotDirectChat :one
--
-- Creates the direct chat of a person and an integration's bot, or nothing
-- when it exists (no row). It is not end-to-end encrypted (a bot holds no
-- keys): closed, without an MLS group.
--
INSERT INTO chats (workspace, kind, visibility, created_by, direct_key)
VALUES (sqlc.arg(workspace)::UUID, 'direct', 'closed', sqlc.narg(created_by)::UUID, sqlc.arg(direct_key)::TEXT)
ON CONFLICT (workspace, direct_key) WHERE direct_key IS NOT NULL DO NOTHING
RETURNING *;

-- name: SelectChatByDirectKey :one
SELECT * FROM chats WHERE workspace = sqlc.arg(workspace)::UUID AND direct_key = sqlc.arg(direct_key)::TEXT;

-- name: SelectChat :one
--
-- A chat with its number of members.
--
SELECT
    sqlc.embed(c),
    (SELECT COUNT(1) FROM chats_members m WHERE m.workspace = c.workspace AND m.chat = c.id) AS members_count
FROM chats c
WHERE c.workspace = sqlc.arg(workspace)::UUID AND c.id = sqlc.arg(id)::UUID;

-- name: SelectChatForUpdate :one
--
-- Locks a chat row, serializing the changes of a chat.
--
SELECT * FROM chats
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
FOR UPDATE;

-- name: UpdateChat :one
--
-- Partial update: a NULL argument means "no change".
--
UPDATE chats SET
    name               = COALESCE(sqlc.narg(name)::TEXT, name),
    description        = COALESCE(sqlc.narg(description)::TEXT, description),
    visibility         = COALESCE(sqlc.narg(visibility)::chat_visibility, visibility),
    members_can_invite = COALESCE(sqlc.narg(members_can_invite)::BOOLEAN, members_can_invite),
    state              = COALESCE(sqlc.narg(state)::chat_state, state),
    updated_at         = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING *;

-- name: DeleteChat :execrows
DELETE FROM chats WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID;

-- name: NextChatSeq :one
--
-- Takes the next number of a chat's change log, locking the chat row until
-- the transaction ends.
--
UPDATE chats SET last_seq = last_seq + 1
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID
RETURNING last_seq;

-- name: SelectUserChats :many
--
-- The chats a user is a member of, the default channel first, then most
-- recently active first, with the
-- user's membership, and for a direct chat the other member (`peer`), even
-- after they left the workspace. Hidden, archived and private chats only
-- when asked.
--
SELECT
    sqlc.embed(c),
    sqlc.embed(m),
    (SELECT COUNT(1) FROM chats_members cm WHERE cm.workspace = c.workspace AND cm.chat = c.id) AS members_count,
    o."user" AS peer
FROM chats_members m
JOIN chats c ON c.workspace = m.workspace AND c.id = m.chat
-- A direct chat has two members, or one (with oneself): at most one row
-- joins.
LEFT JOIN chats_members o
    ON c.kind = 'direct' AND o.workspace = c.workspace AND o.chat = c.id AND o."user" <> m."user"
WHERE m.workspace = sqlc.arg(workspace)::UUID
  AND m."user" = sqlc.arg(user_id)::UUID
  AND (sqlc.narg(kind)::chat_kind IS NULL OR c.kind = sqlc.narg(kind)::chat_kind)
  AND (sqlc.arg(with_hidden)::BOOLEAN OR NOT m.hidden)
  AND (sqlc.arg(with_archived)::BOOLEAN OR c.state <> 'archived')
  AND (sqlc.arg(with_private)::BOOLEAN OR c.visibility <> 'private')
ORDER BY c.is_default DESC, COALESCE(c.last_message_at, c.created_at) DESC, c.id DESC;

-- name: SelectChannelDirectory :many
--
-- Public channels of a workspace that are not archived, with their number
-- of members and whether the user is one of them: the default one first,
-- then by name; or, with `by_members`, most members first, then by name.
--
SELECT
    sqlc.embed(c),
    m.members_count,
    EXISTS (
        SELECT 1 FROM chats_members cm
        WHERE cm.workspace = c.workspace AND cm.chat = c.id AND cm."user" = sqlc.arg(user_id)::UUID
    ) AS is_member
FROM chats c
CROSS JOIN LATERAL (
    SELECT COUNT(1) AS members_count FROM chats_members cm WHERE cm.workspace = c.workspace AND cm.chat = c.id
) m
WHERE c.workspace = sqlc.arg(workspace)::UUID
  AND c.kind = 'channel'
  AND c.visibility = 'public'
  AND c.state <> 'archived'
  AND (sqlc.narg(name)::TEXT IS NULL OR c.name ILIKE '%' || sqlc.narg(name)::TEXT || '%')
ORDER BY
    (c.is_default AND NOT sqlc.arg(by_members)::BOOLEAN) DESC,
    CASE WHEN sqlc.arg(by_members)::BOOLEAN THEN m.members_count END DESC NULLS LAST,
    LOWER(c.name),
    c.id
LIMIT sqlc.arg(max_rows)::INTEGER OFFSET sqlc.arg(skip_rows)::INTEGER;

-- name: SearchGrantableChats :many
--
-- The chats whose participants a user can grant access to: those the user
-- takes part in and the public channels, but direct chats (grant their
-- members instead) and archived chats, by name, with their number of
-- members.
--
SELECT
    sqlc.embed(c),
    (SELECT COUNT(1) FROM chats_members cm WHERE cm.workspace = c.workspace AND cm.chat = c.id) AS members_count
FROM chats c
WHERE c.workspace = sqlc.arg(workspace)::UUID
  AND c.kind <> 'direct'
  AND c.state <> 'archived'
  AND ((c.kind = 'channel' AND c.visibility = 'public')
       OR EXISTS (
           SELECT 1 FROM chats_members cm
           WHERE cm.workspace = c.workspace AND cm.chat = c.id AND cm."user" = sqlc.arg(user_id)::UUID
       ))
  AND (sqlc.narg(name)::TEXT IS NULL OR c.name ILIKE '%' || sqlc.narg(name)::TEXT || '%')
ORDER BY LOWER(c.name) NULLS LAST, c.id
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: CountChannelDirectory :one
SELECT COUNT(1) FROM chats c
WHERE c.workspace = sqlc.arg(workspace)::UUID
  AND c.kind = 'channel'
  AND c.visibility = 'public'
  AND c.state <> 'archived'
  AND (sqlc.narg(name)::TEXT IS NULL OR c.name ILIKE '%' || sqlc.narg(name)::TEXT || '%');

-- Members ----------------------------------------------------------------

-- name: InsertChatMembers :many
--
-- Adds members with a role; users already members are left as they are.
-- Returns the users actually added.
--
INSERT INTO chats_members (workspace, chat, "user", role)
SELECT sqlc.arg(workspace)::UUID, sqlc.arg(chat)::UUID, u, sqlc.arg(role)::chat_member_role
FROM UNNEST(sqlc.arg(users)::UUID[]) AS u
ON CONFLICT (workspace, chat, "user") DO NOTHING
RETURNING "user";

-- name: SelectChatMember :one
SELECT * FROM chats_members
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: SelectChatMembers :many
--
-- Members of a chat, admins first, then by join date. Members removed
-- from the workspace are left out: their chat membership is dormant
-- until they are added back.
--
SELECT sqlc.embed(cm), COUNT(1) OVER() AS full_count
FROM chats_members cm
JOIN users_workspaces uw ON uw."user" = cm."user" AND uw.workspace = cm.workspace AND uw.active IS TRUE
WHERE cm.workspace = sqlc.arg(workspace)::UUID AND cm.chat = sqlc.arg(chat)::UUID
ORDER BY cm.role, cm.joined_at, cm."user"
LIMIT sqlc.arg(max_rows)::INTEGER OFFSET sqlc.arg(skip_rows)::INTEGER;

-- name: SelectChatMemberIDs :many
SELECT "user" FROM chats_members WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID;

-- name: CountChatMembers :one
SELECT
    COUNT(1) AS members,
    COUNT(1) FILTER (WHERE role = 'admin') AS admins
FROM chats_members
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID;

-- name: UpdateChatMemberRole :one
UPDATE chats_members SET role = sqlc.arg(role)::chat_member_role
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND "user" = sqlc.arg(user_id)::UUID
RETURNING *;

-- name: UpdateChatMemberPrefs :one
--
-- A member's own preferences. A NULL argument means "no change". `muted`
-- sets the mute and its end together: `muted_until` NULL mutes until the
-- member turns it back on, and unmuting clears the end.
--
UPDATE chats_members SET
    notify      = COALESCE(sqlc.narg(notify)::chat_notify, notify),
    muted       = COALESCE(sqlc.narg(muted)::BOOLEAN, muted),
    muted_until = CASE
        WHEN sqlc.narg(muted)::BOOLEAN IS NULL THEN muted_until
        WHEN sqlc.narg(muted)::BOOLEAN THEN sqlc.narg(muted_until)::TIMESTAMPTZ
        ELSE NULL
    END,
    hidden      = COALESCE(sqlc.narg(hidden)::BOOLEAN, hidden)
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND "user" = sqlc.arg(user_id)::UUID
RETURNING *;

-- name: DeleteChatMember :execrows
DELETE FROM chats_members
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- Bans -------------------------------------------------------------------

-- name: InsertChatBan :exec
INSERT INTO chats_bans (workspace, chat, "user", banned_by)
VALUES (sqlc.arg(workspace)::UUID, sqlc.arg(chat)::UUID, sqlc.arg(user_id)::UUID, sqlc.narg(banned_by)::UUID)
ON CONFLICT (workspace, chat, "user") DO NOTHING;

-- name: DeleteChatBan :execrows
DELETE FROM chats_bans
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND "user" = sqlc.arg(user_id)::UUID;

-- name: SelectChatBans :many
--
-- Bans of a chat, most recent first.
--
SELECT * FROM chats_bans
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID
ORDER BY created_at DESC, "user"
LIMIT sqlc.arg(max_rows)::INTEGER OFFSET sqlc.arg(skip_rows)::INTEGER;

-- name: CountChatBans :one
SELECT COUNT(1) FROM chats_bans WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID;

-- name: IsChatBanned :one
SELECT EXISTS (
    SELECT 1 FROM chats_bans
    WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND "user" = sqlc.arg(user_id)::UUID
);

-- Change log ---------------------------------------------------------------

-- name: InsertChatEvent :one
INSERT INTO chats_events (workspace, chat, seq, "type", "data", recipients)
VALUES (
    sqlc.arg(workspace)::UUID,
    sqlc.arg(chat)::UUID,
    sqlc.arg(seq)::BIGINT,
    sqlc.arg(event_type)::TEXT,
    sqlc.arg(event_data)::JSONB,
    sqlc.narg(recipients)::UUID[]
)
RETURNING *;

-- name: SelectChatEventsAfter :many
--
-- A chat's changes after `after`, for a user (events restricted to other
-- users are left out), oldest first. `since` bounds the scan to the
-- retention window, so partitions outside it are skipped.
--
SELECT * FROM chats_events
WHERE workspace = sqlc.arg(workspace)::UUID
  AND chat = sqlc.arg(chat)::UUID
  AND seq > sqlc.arg(after)::BIGINT
  AND id >= sqlc.arg(since)::UUID
  AND (recipients IS NULL OR sqlc.arg(user_id)::UUID = ANY(recipients))
ORDER BY seq
LIMIT sqlc.arg(max_rows)::INTEGER;

-- name: SelectChatFirstEventSeq :one
--
-- The first seq the change log still holds for a chat within the retention
-- window (`since`); 0 when it holds none.
--
SELECT COALESCE(MIN(seq), 0)::BIGINT AS first_seq FROM chats_events
WHERE workspace = sqlc.arg(workspace)::UUID AND chat = sqlc.arg(chat)::UUID AND id >= sqlc.arg(since)::UUID;

-- name: LockWorkspaceMembership :one
--
-- Whether a user is an active member of a workspace now; no row when they
-- have no membership. It cannot change until the transaction ends.
--
SELECT active FROM users_workspaces
WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
FOR SHARE;

-- name: CloseUserDirectChats :many
--
-- Makes the open direct chats of a user who left a workspace read-only.
-- Direct chats never change state otherwise, so `closed` tells that one
-- of the pair left.
--
UPDATE chats SET state = 'closed', updated_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND kind = 'direct' AND state = 'open'
  AND id IN (
      SELECT chat FROM chats_members
      WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
  )
RETURNING *;

-- name: ReopenUserDirectChats :many
--
-- Reopens the closed direct chats of a user back in a workspace, whose
-- other person is still an active member of it.
--
UPDATE chats SET state = 'open', updated_at = NOW()
WHERE workspace = sqlc.arg(workspace)::UUID AND kind = 'direct' AND state = 'closed'
  AND id IN (
      SELECT chat FROM chats_members
      WHERE workspace = sqlc.arg(workspace)::UUID AND "user" = sqlc.arg(user_id)::UUID
  )
  AND NOT EXISTS (
      SELECT 1 FROM chats_members o
      WHERE o.workspace = chats.workspace AND o.chat = chats.id AND o."user" <> sqlc.arg(user_id)::UUID
        AND NOT EXISTS (
            SELECT 1 FROM users_workspaces uw
            WHERE uw."user" = o."user" AND uw.workspace = chats.workspace AND uw.active
        )
  )
RETURNING *;

-- name: SelectDefaultChannel :one
SELECT * FROM chats WHERE workspace = sqlc.arg(workspace)::UUID AND is_default;

-- name: InsertDefaultChannel :one
--
-- Creates a workspace's default channel, named @name, unless it has one.
-- No row when it has one.
--
INSERT INTO chats (workspace, kind, visibility, name, is_default)
VALUES (sqlc.arg(workspace)::UUID, 'channel', 'public', sqlc.arg(name)::TEXT, TRUE)
ON CONFLICT (workspace) WHERE is_default DO NOTHING
RETURNING *;

-- name: InsertDefaultChannelMembers :many
--
-- Puts the active members of a workspace (only @user_id when set) in its
-- default channel, read up to now; those already in it are left as they
-- are. Returns who was added.
--
INSERT INTO chats_members (workspace, chat, "user", role, last_read_seq)
SELECT c.workspace, c.id, uw."user", 'member', c.last_seq
FROM chats c
JOIN users_workspaces uw ON uw.workspace = c.workspace AND uw.active
WHERE c.workspace = sqlc.arg(workspace)::UUID AND c.is_default
  AND (sqlc.narg(user_id)::UUID IS NULL OR uw."user" = sqlc.narg(user_id)::UUID)
ON CONFLICT (workspace, chat, "user") DO NOTHING
RETURNING "user";
