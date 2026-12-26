

-- name: InsertWorkspace :one
--
-- Storage assignment is sticky: a workspace keeps its initial storage
-- for its whole lifetime — there is no UPDATE path for the column
-- (UpdateWorkspace below excludes it on purpose). At create time the
-- caller may either:
--
--   * pass an explicit storage id (validated by the FK),
--   * pass @no_storage, for a workspace without one on purpose, or
--   * pass NULL, in which case the COALESCE falls back to the instance
--     default storage. If no default is configured either, the row ends
--     up with storage = NULL — that is intentional and matches the
--     "else it has no storage" requirement. AssignDefaultStorage gives it
--     one later.
--
INSERT INTO workspaces
(
    name,         -- $1
    slug,         -- $2
    description,  -- $3
    no_storage,   -- @no_storage
    storage,      -- @storage
    external_id   -- @external_id
)
VALUES (
    $1,
    $2,
    $3,
    sqlc.arg(no_storage)::BOOLEAN,
    CASE WHEN NOT sqlc.arg(no_storage)::BOOLEAN
        THEN COALESCE(sqlc.narg(storage)::UUID, (SELECT id FROM storages WHERE is_default IS TRUE)) END,
    sqlc.narg(external_id)::TEXT
)
RETURNING *;

-- name: SelectWorkspaceByID :one
--
-- A deleted workspace is not found: see SelectWorkspaceDeletedAt.
--
SELECT w.*, wp.plan
FROM workspaces w
  LEFT JOIN workspaces_plans wp ON wp.workspace = w.id
WHERE w.id = $1
  AND w.deleted_at IS NULL;

-- name: SelectWorkspaceBySlug :one
SELECT w.*, wp.plan
FROM workspaces w
  LEFT JOIN workspaces_plans wp ON wp.workspace = w.id
WHERE w.slug = $1
  AND w.deleted_at IS NULL;

-- name: SelectWorkspaceByExternalID :one
--
-- The workspace a SaaS manages under this identifier, deleted or not.
--
SELECT w.*, wp.plan
FROM workspaces w
  LEFT JOIN workspaces_plans wp ON wp.workspace = w.id
WHERE w.external_id = sqlc.arg(external_id)::TEXT;

-- name: SelectWorkspaceExternalID :one
--
-- The external id of a workspace, deleted or not: NULL for a local one.
--
SELECT external_id FROM workspaces WHERE id = sqlc.arg(id)::UUID;

-- name: SetWorkspaceOwner :exec
--
-- Names the owner a SaaS invited for a managed workspace (NULL: none).
--
UPDATE workspaces SET "owner" = sqlc.narg(owner)::UUID WHERE id = sqlc.arg(id)::UUID;

-- name: SelectUserWorkspaceInfos :one
SELECT * FROM users_workspaces WHERE "user" = $1 AND workspace = $2;

-- name: UpdateWorkspace :one
--
-- NULL arguments leave their column unchanged.
--
-- Storage is intentionally not updatable here. Once a workspace has a
-- storage assigned, that choice is permanent (only a separate migration
-- tool can move it). The one allowed transition — assigning a storage to
-- a workspace that has none — is handled by SetWorkspaceStorage below,
-- which guards on `storage IS NULL` so this UpdateWorkspace path never
-- needs to touch the column.
--
UPDATE workspaces SET
    "name" = COALESCE(sqlc.narg(name), workspaces.name),
    "slug" = COALESCE(sqlc.narg(slug), workspaces.slug),
    "description" = COALESCE(sqlc.narg(description), workspaces.description),
    "state" = COALESCE(sqlc.narg(state)::workspace_state, workspaces.state)
WHERE id = $1
  AND deleted_at IS NULL
RETURNING *;

-- name: SetWorkspaceStorage :execrows
--
-- Sticky-once assignment: a workspace can transition from "no storage"
-- to "this storage" exactly once. The `storage IS NULL` guard prevents
-- overwriting an already-set value, so callers can decide after the
-- fact what zero rows-affected means (workspace missing vs storage
-- already set) without holding any lock between a read and a write.
--
UPDATE workspaces SET storage = $2, no_storage = FALSE
WHERE id = $1 AND storage IS NULL;

-- name: AssignDefaultStorage :many
--
-- Gives the default storage to the workspaces waiting for one, deleted ones
-- included (they can be restored): those created while the instance had no
-- default storage, not those without a storage on purpose (no_storage).
--
UPDATE workspaces SET storage = s.id
FROM storages s
WHERE s.is_default
  AND workspaces.storage IS NULL
  AND NOT workspaces.no_storage
RETURNING workspaces.id, workspaces.slug;

-- name: SelectWorkspaceIsMember :one
SELECT EXISTS (
    SELECT 1
    FROM users_workspaces
      JOIN workspaces w ON w.id = users_workspaces.workspace AND w.deleted_at IS NULL
    WHERE workspace = $1
    AND "user" = $2
    AND active IS TRUE
    AND
    CASE
      WHEN sqlc.narg(is_admin)::BOOLEAN IS NOT NULL AND sqlc.narg(is_admin)::BOOLEAN IS TRUE
      THEN is_admin IS TRUE
      ELSE TRUE
    END
);

-- name: SelectWorkspaceAdmins :many
SELECT "user" FROM users_workspaces
  WHERE
    is_admin IS true
  AND
    active IS true
  AND
    workspace = $1;

-- name: SelectUserWorkspaces :many
SELECT w.*, wp.plan
FROM workspaces w
  LEFT JOIN workspaces_plans wp ON wp.workspace = w.id
WHERE w.deleted_at IS NULL
  AND w.id IN (
    SELECT workspace
    FROM users_workspaces
    WHERE "user" = $1
    AND active IS TRUE
);

-- name: SelectUserWorkspaceMemberships :many
-- Returns workspace memberships for a user with workspace slug.
SELECT w.id, w.slug, uw.is_admin, uw.added_on
FROM users_workspaces uw
  JOIN workspaces w ON w.id = uw.workspace
WHERE uw."user" = $1
  AND uw.active IS TRUE
  AND w.deleted_at IS NULL
ORDER BY uw.added_on ASC;

-- name: CountWorkspaces :one
--
-- Deleted workspaces waiting for the purge are not counted.
--
SELECT COUNT(1) FROM workspaces WHERE deleted_at IS NULL;

-- name: CountActiveMemberships :one
--
-- How many active memberships all workspaces in use have, for metrics.
--
SELECT COUNT(1)
FROM users_workspaces uw
  JOIN workspaces w ON w.id = uw.workspace AND w.deleted_at IS NULL
WHERE uw.active IS TRUE;

-- name: CountActiveWorkspaceMembers :one
--
-- The people of a workspace, as its plan's users quota counts them: the
-- bots of its integrations are left out.
--
SELECT COUNT(1) FROM users_workspaces uw
  JOIN users u ON u.id = uw."user" AND u.kind = 'person'
WHERE uw.workspace = $1 AND uw.active IS TRUE;

-- name: SelectActiveWorkspaceMemberEmails :many
--
-- The email addresses of the people who are active members of a workspace
-- (bots left out), to count those outside its allowed email domains.
--
SELECT u.email FROM users_workspaces uw
  JOIN users u ON u.id = uw."user" AND u.kind = 'person'
WHERE uw.workspace = $1 AND uw.active IS TRUE;

-- name: SelectActiveWorkspaceMembersByEmail :many
--
-- The active members of a workspace with one of these addresses
-- (lowercase).
--
SELECT u.id, u.email FROM users_workspaces uw
JOIN users u ON u.id = uw."user"
WHERE uw.workspace = sqlc.arg(workspace)::UUID
  AND uw.active IS TRUE
  AND u.email = ANY(sqlc.arg(emails)::TEXT[]);

-- name: SelectActiveWorkspaceMembersIn :many
--
-- Returns the subset of `@users` that are active members of the given
-- workspace. Used by callers (e.g. projects.Create) that need to
-- validate a batch of user IDs against workspace membership in a single
-- round-trip. Callers diff the result against the input list to
-- identify missing users.
--
SELECT "user" FROM users_workspaces
WHERE workspace = $1
  AND active IS TRUE
  AND "user" = ANY(sqlc.arg(users)::UUID[]);

-- name: SearchWorkspaceMembers :many
--
-- Search active members of a workspace, with optional filters. Joins
-- the user row with their workspace-specific names (if any) and their
-- instance-level names (if any).
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @words:   each word is found, case- and accent-insensitive, inside the
--             effective first_name, last_name or nickname, the position, the email,
--             or a bot's mention handle (search_words_match).
--   @kind:    people only, or bots only.
--   @rank_patterns: the words escaped for regular expressions: members
--             where one starts a field, or a word within it, come first
--             (search_words_start). NULL keeps @order_by alone.
--   @email:   exact email match.
--   @admin:   when TRUE, restrict to workspace admins.
--   @order_by: 'name' (last then first name), 'joined' (newest first) or
--             'admins_first' (admins, then by name).
--   @not_in_group:   leaves out the members of this group.
--   @not_in_project: leaves out the members of this project, its own and
--                    its group's.
--   @not_in_project_group: leaves out the members of this project group.
--   @not_in_chat:    leaves out the participants of this chat.
--   @exclude:        leaves out these users.
--   @call_bots:      only the bots of integrations that join calls.
--   @project: when set, restrict to users that are members of this project.
--             The project must belong to `$1` (workspace) or no rows match —
--             prevents leaking project membership across workspaces even if
--             a stale project id is passed.
--
-- Display values:
--   workspace-specific names win over instance-level via COALESCE on the
--   SELECT list. The WHERE clause does NOT use COALESCE so trigram
--   indexes remain usable.
--
-- Indexes used (words are matched on the workspace's members, folded,
-- without an index):
--   uw join                    users_workspaces_unique("user", workspace)
--   email exact match          users_email_unique          B-tree
--   project EXISTS subquery    users_projects_unique("user", project), and the group branch of projects_members
--
SELECT
    sqlc.embed(u),
    uw.is_admin,
    uw.added_on,
    COALESCE(unw.title,       uni.title)       AS title,
    COALESCE(unw.first_name,  uni.first_name)  AS first_name,
    COALESCE(unw.middle_name, uni.middle_name) AS middle_name,
    COALESCE(unw.last_name,   uni.last_name)   AS last_name,
    COALESCE(unw.nickname,    uni.nickname)    AS nickname,
    uw.position,
    uw.picture,
    uw.picture_color,
    COUNT(1) OVER() AS full_count
FROM users u
JOIN users_workspaces uw
    ON uw."user" = u.id
    AND uw.workspace = $1
    AND uw.active IS TRUE
LEFT JOIN users_names unw ON unw."user" = u.id AND unw.workspace = $1
LEFT JOIN users_names uni ON uni."user" = u.id AND uni.workspace IS NULL
LEFT JOIN integrations i ON i.bot = u.id
WHERE
    (sqlc.narg('words')::TEXT[] IS NULL OR search_words_match(
        ARRAY[COALESCE(unw.first_name, uni.first_name), COALESCE(unw.last_name, uni.last_name),
              CASE WHEN u.kind = 'bot' THEN i.handle ELSE u.email END,
              COALESCE(unw.nickname, uni.nickname), uw.position],
        sqlc.narg('words')::TEXT[]))
    AND (sqlc.narg('kind')::user_kind IS NULL OR u.kind = sqlc.narg('kind')::user_kind)
    AND CASE WHEN sqlc.narg('email')::TEXT IS NOT NULL
        THEN u.email = sqlc.narg('email')::TEXT
        ELSE TRUE END
    AND CASE WHEN COALESCE(sqlc.narg('admin')::BOOL, FALSE) IS TRUE
        THEN uw.is_admin IS TRUE
        ELSE TRUE END
    AND (sqlc.narg('not_in_group')::UUID IS NULL OR NOT EXISTS (
        SELECT 1 FROM workspaces_groups_members gm
        WHERE gm."group" = sqlc.narg('not_in_group')::UUID AND gm."user" = u.id))
    AND (sqlc.narg('not_in_project')::UUID IS NULL OR NOT EXISTS (
        SELECT 1 FROM projects_members up
        WHERE up.project = sqlc.narg('not_in_project')::UUID AND up."user" = u.id))
    AND (sqlc.narg('not_in_project_group')::UUID IS NULL OR NOT EXISTS (
        SELECT 1 FROM projects_groups_members pgm
        WHERE pgm."group" = sqlc.narg('not_in_project_group')::UUID AND pgm."user" = u.id))
    AND (sqlc.narg('not_in_chat')::UUID IS NULL OR NOT EXISTS (
        SELECT 1 FROM chats_members cm
        WHERE cm.workspace = $1 AND cm.chat = sqlc.narg('not_in_chat')::UUID AND cm."user" = u.id))
    AND (NOT sqlc.arg('call_bots')::BOOLEAN OR (
        i.removed_at IS NULL AND i.state = 'active' AND octet_length(i.secret_hash) > 0
        AND i.manifest -> 'events' @> '["call.invited"]'::JSONB
        AND i.manifest -> 'scopes' @> '["calls:read"]'::JSONB))
    AND (COALESCE(cardinality(sqlc.narg('exclude')::UUID[]), 0) = 0
         OR NOT (u.id = ANY(sqlc.narg('exclude')::UUID[])))
ORDER BY
    CASE WHEN sqlc.narg('rank_patterns')::TEXT[] IS NOT NULL AND NOT search_words_start(
        ARRAY[COALESCE(unw.first_name, uni.first_name), COALESCE(unw.last_name, uni.last_name),
              CASE WHEN u.kind = 'bot' THEN i.handle ELSE u.email END,
              COALESCE(unw.nickname, uni.nickname), uw.position],
        sqlc.narg('rank_patterns')::TEXT[]) THEN 1 ELSE 0 END ASC,
    CASE WHEN sqlc.arg('order_by')::TEXT = 'admins_first' AND uw.is_admin THEN 0 ELSE 1 END ASC,
    CASE WHEN sqlc.arg('order_by')::TEXT = 'joined' THEN uw.added_on END DESC NULLS LAST,
    COALESCE(unw.last_name,  uni.last_name)  ASC NULLS LAST,
    COALESCE(unw.first_name, uni.first_name) ASC NULLS LAST,
    u.email ASC
LIMIT $2 OFFSET $3;

-- name: SelectWorkspaceMembersByIDs :many
--
-- Batch variant of SelectWorkspaceMember: returns one row per user id
-- in `@users` that is or was a member of the workspace (`member_active`
-- is FALSE for a removed member), with the same effective-name
-- resolution (workspace-specific overrides instance-level via
-- COALESCE). Unknown / never-member ids simply produce no row — callers diff against the input slice if
-- they need to report missing users.
--
-- The result set is bounded by the input slice size; route layer
-- caps it (see `/workspaces/members_batch`).
--
-- Indexes used:
--   uw lookup       users_workspaces_unique("user", workspace)
--   u  pk           users_pk(id) for the ANY filter
--
SELECT
    sqlc.embed(u),
    uw.is_admin,
    uw.added_on,
    uw.active AS member_active,
    COALESCE(unw.title,       uni.title)       AS title,
    COALESCE(unw.first_name,  uni.first_name)  AS first_name,
    COALESCE(unw.middle_name, uni.middle_name) AS middle_name,
    COALESCE(unw.last_name,   uni.last_name)   AS last_name,
    COALESCE(unw.nickname,    uni.nickname)    AS nickname,
    uw.position,
    uw.picture,
    uw.picture_color
FROM users u
JOIN users_workspaces uw
    ON uw."user" = u.id
    AND uw.workspace = $1
LEFT JOIN users_names unw ON unw."user" = u.id AND unw.workspace = $1
LEFT JOIN users_names uni ON uni."user" = u.id AND uni.workspace IS NULL
WHERE u.id = ANY(sqlc.arg(users)::UUID[])
ORDER BY u.id ASC;

-- name: SelectWorkspaceMember :one
--
-- Returns one workspace member (by user id), removed ones included
-- (`member_active` FALSE), with their effective name fields —
-- workspace-specific row wins over instance-level via COALESCE on the
-- SELECT list, same display rules as SearchWorkspaceMembers. Returns no
-- row when the user never was a member of the workspace (callers map
-- that to a 404).
--
-- Indexes used:
--   uw lookup       users_workspaces_unique("user", workspace)
--
SELECT
    sqlc.embed(u),
    uw.is_admin,
    uw.added_on,
    uw.active AS member_active,
    COALESCE(unw.title,       uni.title)       AS title,
    COALESCE(unw.first_name,  uni.first_name)  AS first_name,
    COALESCE(unw.middle_name, uni.middle_name) AS middle_name,
    COALESCE(unw.last_name,   uni.last_name)   AS last_name,
    COALESCE(unw.nickname,    uni.nickname)    AS nickname,
    uw.position,
    uw.picture,
    uw.picture_color
FROM users u
JOIN users_workspaces uw
    ON uw."user" = u.id
    AND uw.workspace = $2
LEFT JOIN users_names unw ON unw."user" = u.id AND unw.workspace = $2
LEFT JOIN users_names uni ON uni."user" = u.id AND uni.workspace IS NULL
WHERE u.id = $1;

-- name: InsertUserWorkspace :one
INSERT INTO users_workspaces ("user", workspace, active, is_admin)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: AddUserWorkspace :one
--
-- Adds a member, or brings back a removed one (their membership row is
-- kept dormant). Returns no row when the user already is an active
-- member.
--
INSERT INTO users_workspaces ("user", workspace, active, is_admin, invited_at)
VALUES ($1, $2, TRUE, $3, $4)
ON CONFLICT ("user", workspace) DO UPDATE SET
    active     = TRUE,
    is_admin   = EXCLUDED.is_admin,
    added_on   = NOW(),
    invited_at = COALESCE(EXCLUDED.invited_at, users_workspaces.invited_at)
WHERE users_workspaces.active IS FALSE
RETURNING *;

-- name: SetUserWorkspacePosition :execrows
--
-- Sets the position of an active member in a workspace; NULL clears it.
-- 0 rows means they are not an active member.
--
UPDATE users_workspaces SET position = sqlc.narg(position)::TEXT
WHERE "user" = sqlc.arg(user_id)::UUID AND workspace = sqlc.arg(workspace)::UUID AND active IS TRUE;

-- name: SetUserWorkspacePicture :one
--
-- Sets the profile picture of an active member in a workspace and its
-- colour; NULLs clear them. Returns the picture it replaces (NULL without
-- one); no row when they are not an active member. The row is locked
-- first, so two changes of one member's picture follow each other.
--
WITH old AS (
    SELECT uw.picture FROM users_workspaces uw
    WHERE uw."user" = sqlc.arg(user_id)::UUID AND uw.workspace = sqlc.arg(workspace)::UUID AND uw.active IS TRUE
    FOR UPDATE
)
UPDATE users_workspaces uw SET
    picture       = sqlc.narg(picture)::UUID,
    picture_color = sqlc.narg(picture_color)::TEXT
FROM old
WHERE uw."user" = sqlc.arg(user_id)::UUID AND uw.workspace = sqlc.arg(workspace)::UUID AND uw.active IS TRUE
RETURNING old.picture AS previous;

-- name: DeactivateUserWorkspace :execrows
--
-- Removes a member: the row stays, inactive and without admin rights,
-- so their names and project and chat memberships come back if they are
-- added again. 0 rows means they were not an active member.
--
UPDATE users_workspaces SET active = FALSE, is_admin = FALSE
WHERE "user" = $1 AND workspace = $2 AND active IS TRUE;

-- name: MarkUserWorkspaceInvited :one
--
-- Records that an invitation was sent to an active member, unless one
-- was sent after @before. Returns no row in that case.
--
UPDATE users_workspaces SET invited_at = NOW()
WHERE "user" = $1 AND workspace = $2 AND active IS TRUE
  AND (invited_at IS NULL OR invited_at <= sqlc.arg(before)::TIMESTAMPTZ)
RETURNING invited_at;

-- name: UpdateUserWorkspaceAdmin :exec
UPDATE users_workspaces
SET is_admin = $3
WHERE "user" = $1 AND workspace = $2;

-- name: SelectWorkspaces :many
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @name:      partial match on workspace name (ILIKE %...%)
--   @slug:      partial match on workspace slug (LIKE %...%, slugs are lowercase)
--   @deleted:   TRUE: deleted workspaces only (waiting for their purge);
--               FALSE: workspaces in use only
--
-- Workspaces in use come first, then deleted ones, each by slug.
--
-- No indexes used (workspaces are not to be scaled)
--
SELECT sqlc.embed(w), wp.plan, COUNT(1) OVER() AS full_count
FROM workspaces w
  LEFT JOIN workspaces_plans wp ON wp.workspace = w.id
WHERE
  CASE WHEN sqlc.narg('name')::TEXT IS NOT NULL
    THEN w.name ILIKE ('%' || sqlc.narg('name')::TEXT || '%')
    ELSE TRUE END
  AND CASE WHEN sqlc.narg('slug')::TEXT IS NOT NULL
    THEN w.slug LIKE ('%' || sqlc.narg('slug')::TEXT || '%')
    ELSE TRUE END
  AND (sqlc.narg('deleted')::BOOL IS NULL OR (w.deleted_at IS NOT NULL) = sqlc.narg('deleted')::BOOL)
ORDER BY w.deleted_at IS NOT NULL, w.slug ASC
LIMIT $1 OFFSET $2;

-- name: SelectWorkspaceSlugsLike :many
--
-- Workspace slugs that are @base or @base followed by a -suffix. Used to
-- pick a free slug on creation (base, base-2, ...). Slugs only hold
-- [a-z0-9-], so LIKE needs no escaping.
--
SELECT slug
FROM workspaces
WHERE slug = sqlc.arg(base)::TEXT OR slug LIKE sqlc.arg(base)::TEXT || '-%';

-- name: SelectWorkspaceSlugTaken :one
--
-- Whether a workspace has this slug, a deleted one not purged yet included:
-- it keeps its slug.
--
SELECT EXISTS (SELECT 1 FROM workspaces WHERE slug = sqlc.arg(slug)::TEXT);

-- name: SelectWorkspaceDeletedAt :one
--
-- When a workspace was deleted (NULL while in use), whether deleted or
-- not: tells a missing workspace (no row) from a deleted one.
--
SELECT deleted_at FROM workspaces WHERE id = $1;

-- name: SoftDeleteWorkspace :one
--
-- Marks a workspace deleted. No row when it does not exist or is already
-- deleted.
--
UPDATE workspaces SET deleted_at = NOW()
WHERE id = $1
  AND deleted_at IS NULL
RETURNING *;

-- name: RestoreWorkspace :one
--
-- Brings back a workspace deleted after @since (later ones are due for the
-- purge, which may be deleting their files). No row when it does not
-- exist, is not deleted or was deleted before @since.
--
UPDATE workspaces SET deleted_at = NULL
WHERE id = $1
  AND deleted_at >= sqlc.arg(since)::TIMESTAMPTZ
RETURNING *;

-- name: SelectWorkspacesToPurge :many
--
-- Workspaces deleted before @before, oldest first, for the purge job.
--
SELECT id
FROM workspaces
WHERE deleted_at < sqlc.arg(before)::TIMESTAMPTZ
ORDER BY deleted_at ASC
LIMIT sqlc.arg(max_count)::INT;

-- name: PurgeWorkspace :execrows
--
-- Deletes for good a workspace deleted before @before, with everything
-- referencing it (foreign keys cascade). Never a workspace in use, nor one
-- restored and deleted again since the purge listed it.
--
DELETE FROM workspaces
WHERE id = $1
  AND deleted_at < sqlc.arg(before)::TIMESTAMPTZ;
