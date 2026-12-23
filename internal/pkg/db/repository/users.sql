-- name: SelectUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: SelectUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: CountUsersActive :one
--
-- How many user accounts are active, for metrics.
--
SELECT COUNT(1) FROM users WHERE active IS TRUE;

-- name: CountUsersInstanceAdmins :one
SELECT COUNT(1) FROM users where instance_admin = true;

-- name: InsertUser :one
INSERT INTO users
(
    email,          -- $1
    "password",     -- $2
    instance_admin, -- $3
    active,         -- $4
    locale,
    kind
)
VALUES ($1, $2, $3, $4, sqlc.narg(locale), COALESCE(sqlc.narg(kind)::user_kind, 'person'))
RETURNING *;

-- name: UpdateUser :one
--
-- Partial update: only provided (non-NULL) fields are changed.
-- Email is immutable and cannot be updated.
--
--   @password:       hashed password (NULL = no change)
--   @instance_admin: admin flag (NULL = no change)
--   @active:         active flag (NULL = no change)
--   @locale:         user locale (NULL = no change)
--   @time_zone:      IANA time zone (NULL = no change)
--   @clear_time_zone: TRUE clears the time zone (the device's is used)
--
UPDATE users SET
    "password"     = COALESCE(sqlc.narg(password),        users.password),
    instance_admin = COALESCE(sqlc.narg(instance_admin),  users.instance_admin),
    active         = COALESCE(sqlc.narg(active),          users.active),
    locale         = COALESCE(sqlc.narg(locale),          users.locale),
    time_zone      = CASE WHEN sqlc.arg(clear_time_zone)::BOOLEAN THEN NULL
                          ELSE COALESCE(sqlc.narg(time_zone)::TEXT, users.time_zone) END,
    updated_at     = NOW()
WHERE id = $1
RETURNING *;

-- name: SelectUsers :many
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @email:     partial match on user email (LIKE %...%)
--   @workspace: restrict to the current members of this workspace (the
--               membership of who left stays, inactive)
--   @kind:      restrict to people or to bots
--
-- Ordering (via @order, defaults to "creation"):
--   "creation" — by created_at ASC (uses users_created_at_idx B-tree)
--   "email"    — by email ASC
--   "role"     — admins first, then by email
--   "active"   — active first, then by email
--
-- Indexes used:
--   JOIN uw:               users_workspaces_unique("user", workspace)
--   WHERE email LIKE:      users_email_trgm           GIN trigram
--   ORDER BY created_at:   users_created_at_idx       B-tree
--
SELECT sqlc.embed(u), COUNT(1) OVER() AS full_count
FROM users u
  -- Join workspace membership (only materialized when @workspace is set)
  LEFT JOIN users_workspaces uw
    ON uw."user" = u.id
    AND sqlc.narg('workspace')::UUID IS NOT NULL
    AND uw.workspace = sqlc.narg('workspace')
    AND uw.active IS TRUE
WHERE
  CASE WHEN sqlc.narg('email')::TEXT IS NOT NULL
    THEN u.email LIKE ('%' || sqlc.narg('email')::TEXT || '%')
    ELSE TRUE END
  AND CASE WHEN sqlc.narg('workspace')::UUID IS NOT NULL
    THEN uw.workspace IS NOT NULL
    ELSE TRUE END
  AND (sqlc.narg('kind')::user_kind IS NULL OR u.kind = sqlc.narg('kind')::user_kind)

ORDER BY
  -- email ASC/DESC
  CASE WHEN sqlc.narg('order')::TEXT = 'email' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN u.email END ASC,
  CASE WHEN sqlc.narg('order')::TEXT = 'email' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN u.email END DESC,
  -- role: instance_admin DESC = admins first
  CASE WHEN sqlc.narg('order')::TEXT = 'role' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN u.instance_admin END DESC,
  CASE WHEN sqlc.narg('order')::TEXT = 'role' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN u.instance_admin END ASC,
  -- active: active DESC = active first
  CASE WHEN sqlc.narg('order')::TEXT = 'active' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN u.active END DESC,
  CASE WHEN sqlc.narg('order')::TEXT = 'active' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN u.active END ASC,
  -- Secondary sort by email for role/active
  CASE WHEN sqlc.narg('order')::TEXT IN ('role', 'active')
    THEN u.email END ASC,
  -- Default: creation date, respects @desc
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN u.created_at END ASC,
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN u.created_at END DESC
LIMIT $1 OFFSET $2;

-- name: SelectUserIdsInstanceAdmins :many
SELECT id FROM users WHERE instance_admin IS true AND active IS true;

-- name: SelectUsersInstanceAdmins :many
SELECT * FROM users WHERE instance_admin IS true;
