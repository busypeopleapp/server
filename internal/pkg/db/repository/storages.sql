-- name: SelectAllStorages :many
SELECT * FROM storages;

-- name: SelectStorageByID :one
SELECT * FROM storages WHERE id = $1;

-- name: InsertStorage :one
--
-- The first storage to ever be inserted is automatically promoted to the
-- instance default — this avoids a "no usable storage" window between
-- bootstrap and the first explicit SetDefault call. Subsequent inserts get
-- is_default = FALSE; defaults are switched via SetDefault* below.
--
INSERT INTO storages ("type", name, settings, is_default)
VALUES ($1, $2, $3, NOT EXISTS (SELECT 1 FROM storages))
RETURNING *;

-- name: ClearDefaultStorage :exec
--
-- Clears the is_default flag from whichever storage currently holds it. Used
-- as the first leg of an atomic SetDefault swap: the partial unique index
-- "storages_single_default_unique" forbids two TRUE rows existing at once,
-- so the new default cannot be flipped on until the previous one is off.
--
UPDATE storages SET is_default = FALSE, updated_at = NOW()
WHERE is_default = TRUE;

-- name: SetDefaultStorage :execrows
--
-- Marks the given storage as the instance default. Returns the rows-affected
-- count so callers can distinguish "storage missing" (0) from a successful
-- promotion (1). Must be called inside a transaction that has already run
-- ClearDefaultStorage, otherwise the partial unique index will reject the
-- write when another default already exists.
--
UPDATE storages SET is_default = TRUE, updated_at = NOW()
WHERE id = $1;

-- name: UpdateStorage :one
--
-- Partial update: only provided (non-NULL) fields are changed.
-- The "type" is immutable: storages keep their driver type for life.
--
--   @name:     storage display name (NULL = no change)
--   @settings: driver settings as raw JSON bytes (NULL = no change)
--
UPDATE storages SET
    "name"     = COALESCE(sqlc.narg(name),     storages.name),
    settings   = COALESCE(sqlc.narg(settings), storages.settings),
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteStorage :exec
DELETE FROM storages WHERE id = $1;

-- name: SelectStorages :many
--
-- Optional filters (all nullable — NULL means "no filter"):
--   @name: partial match on storage name (ILIKE %...%)
--   @type: exact match on storage type
--
-- Ordering (via @order, defaults to "updated"):
--   "updated" — by updated_at (most recent first by default)
--   "name"    — by name ASC
--
SELECT s.*, COUNT(1) OVER() AS full_count
FROM storages s
WHERE
  CASE WHEN sqlc.narg('name')::TEXT IS NOT NULL
    THEN s."name" ILIKE ('%' || sqlc.narg('name')::TEXT || '%')
    ELSE TRUE END
  AND CASE WHEN sqlc.narg('type')::storage_type IS NOT NULL
    THEN s."type" = sqlc.narg('type')::storage_type
    ELSE TRUE END
ORDER BY
  -- name ASC/DESC
  CASE WHEN sqlc.narg('order')::TEXT = 'name' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN s."name" END ASC,
  CASE WHEN sqlc.narg('order')::TEXT = 'name' AND COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN s."name" END DESC,
  -- Default: updated_at, respects @desc
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, FALSE) = FALSE
    THEN s.updated_at END DESC,
  CASE WHEN COALESCE(sqlc.narg('desc')::BOOL, FALSE) = TRUE
    THEN s.updated_at END ASC
LIMIT $1 OFFSET $2;

-- name: SelectDefaultStorage :one
--
-- Returns the storage flagged as the instance default. The partial unique
-- index "storages_single_default_unique" guarantees at most one such row,
-- so :one is safe. Returns no rows when the instance has no storage at all.
--
SELECT * FROM storages WHERE is_default = TRUE;

-- name: AddStorageUsedBytes :exec
--
-- Applies a signed delta to a storage's byte counter. Callers pass a
-- positive delta when an upload lands and a negative one when content is
-- removed. The "storages_used_bytes_check" constraint rejects any delta
-- that would drive the counter below zero, so an accounting bug surfaces
-- as a failed transaction rather than silent drift.
--
UPDATE storages SET used_bytes = used_bytes + $2, updated_at = NOW()
WHERE id = $1;

-- name: SumStoragesUsedBytes :one
--
-- The bytes all the storages hold, as their counters have it, for metrics.
--
SELECT COALESCE(SUM(used_bytes), 0)::BIGINT FROM storages;
