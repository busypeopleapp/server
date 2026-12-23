-- name: SelectPlanByID :one
SELECT * FROM plans WHERE id = $1;

-- name: SelectPlanByExternalID :one
--
-- The plan a SaaS manages under this identifier.
--
SELECT * FROM plans WHERE external_id = sqlc.arg(external_id)::TEXT;

-- name: InsertPlan :one
INSERT INTO plans
(
    "name",     -- $1
    users,      -- $2
    storage,    -- $3
    messages,   -- $4
    projects,   -- $5
    documents,  -- $6
    call_participants, -- $7
    call_hours, -- $8
    description, -- $9
    external_id -- $10
)
VALUES (
    $1, sqlc.narg(users), sqlc.narg(storage), sqlc.narg(messages), sqlc.narg(projects), sqlc.narg(documents),
    sqlc.narg(call_participants), sqlc.narg(call_hours), sqlc.narg(description), sqlc.narg(external_id)
)
RETURNING *;

-- name: UpdatePlan :one
--
-- Partial update: only provided (non-NULL) fields are changed.
-- ID is immutable and cannot be updated.
--
--   @name:      plan name (NULL = no change)
--   @users:     max users (NULL = no change, negative = remove limit)
--   @storage:   max storage bytes (NULL = no change, negative = remove limit)
--   @messages:  max messages (NULL = no change, negative = remove limit)
--   @projects:  max projects (NULL = no change, negative = remove limit)
--   @documents: max documents (NULL = no change, negative = remove limit)
--   @call_participants: max people in a call (NULL = no change, negative = remove limit)
--   @call_hours: max hours of calls per month (NULL = no change, negative = remove limit)
--   @description: description (NULL = no change, empty = remove it)
--
UPDATE plans SET
    "name"     = COALESCE(sqlc.narg(name),       plans.name),
    users      = CASE WHEN sqlc.narg(users)::INTEGER       < 0 THEN NULL ELSE COALESCE(sqlc.narg(users),      plans.users)     END,
    storage    = CASE WHEN sqlc.narg(storage)::BIGINT      < 0 THEN NULL ELSE COALESCE(sqlc.narg(storage),    plans.storage)   END,
    messages   = CASE WHEN sqlc.narg(messages)::BIGINT     < 0 THEN NULL ELSE COALESCE(sqlc.narg(messages),   plans.messages)  END,
    projects   = CASE WHEN sqlc.narg(projects)::INTEGER    < 0 THEN NULL ELSE COALESCE(sqlc.narg(projects),   plans.projects)  END,
    documents  = CASE WHEN sqlc.narg(documents)::INTEGER   < 0 THEN NULL ELSE COALESCE(sqlc.narg(documents),  plans.documents) END,
    call_participants = CASE WHEN sqlc.narg(call_participants)::INTEGER < 0 THEN NULL
        ELSE COALESCE(sqlc.narg(call_participants), plans.call_participants) END,
    call_hours = CASE WHEN sqlc.narg(call_hours)::INTEGER < 0 THEN NULL
        ELSE COALESCE(sqlc.narg(call_hours), plans.call_hours) END,
    description = CASE WHEN sqlc.narg(description)::TEXT = '' THEN NULL
        ELSE COALESCE(sqlc.narg(description), plans.description) END,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: LockPlan :one
--
-- Locks a plan about to be deleted: no workspace can be given it meanwhile.
--
SELECT id FROM plans WHERE id = $1 FOR UPDATE;

-- name: DeletePlan :exec
DELETE FROM plans WHERE id = $1;

-- name: SelectPlans :many
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @name: partial match on plan name (LIKE %...%)
--
-- Each plan comes with how many workspaces it is assigned to.
--
-- Ordering (via @order, defaults to "updated"):
--   "updated" — by updated_at (most recent first by default)
--   "name"    — by name ASC
--
SELECT q.*,
    (SELECT COUNT(1) FROM workspaces_plans wp WHERE wp.plan = q.id)::BIGINT AS workspaces_count,
    COUNT(1) OVER() AS full_count
FROM plans q
WHERE
  CASE WHEN sqlc.narg('name')::TEXT IS NOT NULL
    THEN q."name" ILIKE ('%' || sqlc.narg('name')::TEXT || '%')
    ELSE TRUE END
ORDER BY
  -- name ASC/DESC
  CASE WHEN sqlc.narg('order')::TEXT = 'name' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN q."name" END ASC,
  CASE WHEN sqlc.narg('order')::TEXT = 'name' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN q."name" END DESC,
  -- Default: updated_at, respects @desc
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN q.updated_at END DESC,
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN q.updated_at END ASC
LIMIT $1 OFFSET $2;

-- name: SelectPlansFeatures :many
SELECT plan, feature FROM plans_features WHERE plan = ANY(sqlc.arg(plans)::UUID[]) ORDER BY plan, feature;

-- name: SelectPlansLimits :many
SELECT plan, key, value FROM plans_limits WHERE plan = ANY(sqlc.arg(plans)::UUID[]) ORDER BY plan, key;

-- name: ReplacePlanFeatures :exec
--
-- Makes `features` the features of a plan.
--
WITH removed AS (
    DELETE FROM plans_features
    WHERE plan = sqlc.arg(plan)::UUID AND NOT feature = ANY(sqlc.arg(features)::TEXT[])
)
INSERT INTO plans_features (plan, feature)
SELECT sqlc.arg(plan)::UUID, f FROM unnest(sqlc.arg(features)::TEXT[]) AS f
ON CONFLICT DO NOTHING;

-- name: UpsertPlanLimit :exec
INSERT INTO plans_limits (plan, key, value)
VALUES (sqlc.arg(plan)::UUID, sqlc.arg(key)::TEXT, sqlc.arg(value)::BIGINT)
ON CONFLICT (plan, key) DO UPDATE SET value = EXCLUDED.value;

-- name: DeletePlanLimit :exec
DELETE FROM plans_limits WHERE plan = sqlc.arg(plan)::UUID AND key = sqlc.arg(key)::TEXT;

-- name: CountPlanWorkspaces :one
--
-- How many workspaces a plan is assigned to.
--
SELECT COUNT(1)::BIGINT FROM workspaces_plans WHERE plan = sqlc.arg(plan)::UUID;
