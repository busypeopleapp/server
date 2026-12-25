--
-- The SFU and TURN nodes of the calls, and the keys of their tokens
-- (`calls_nodes`, `calls_keys`). See internal/pkg/callnodes/README.md
--

-- name: SelectCallNodes :many
--
-- Nodes with their ongoing calls and the devices in them, both 0 for a TURN
-- server. Run it on the primary database: a late replica would show a node
-- without its latest calls.
--
-- Optional filters (all nullable, NULL means "no filter"):
--   @id:   one node
--   @name: partial match on the name (ILIKE %...%)
--   @kind: exact match on the kind
--
-- Ordering (via @order, defaults to "created"): "created" or "name", the
-- oldest or first one first unless @desc.
--
SELECT
    sqlc.embed(n),
    (
        SELECT COUNT(1) FROM chats_calls c
        WHERE c.node = n.id AND c.ended_at IS NULL
    )::BIGINT AS calls,
    (
        SELECT COUNT(DISTINCT (p."call", p."user", p.device)) FROM chats_calls c
        JOIN chats_calls_participants p ON p.workspace = c.workspace AND p."call" = c.id AND p.left_at IS NULL
        WHERE c.node = n.id AND c.ended_at IS NULL
    )::BIGINT AS member_devices,
    (
        SELECT COUNT(DISTINCT (g."call", g.guest, g.device)) FROM chats_calls c
        JOIN chats_calls_guests g ON g.workspace = c.workspace AND g."call" = c.id AND g.left_at IS NULL
        WHERE c.node = n.id AND c.ended_at IS NULL
    )::BIGINT AS guest_devices,
    COUNT(1) OVER() AS full_count
FROM calls_nodes n
WHERE
    (sqlc.narg('id')::UUID IS NULL OR n.id = sqlc.narg('id')::UUID)
    AND (sqlc.narg('name')::TEXT IS NULL OR n.name ILIKE ('%' || sqlc.narg('name')::TEXT || '%'))
    AND (sqlc.narg('kind')::call_node_kind IS NULL OR n.kind = sqlc.narg('kind')::call_node_kind)
ORDER BY
    CASE WHEN sqlc.arg('order')::TEXT = 'name' AND NOT sqlc.arg('desc')::BOOLEAN THEN n.name END ASC,
    CASE WHEN sqlc.arg('order')::TEXT = 'name' AND sqlc.arg('desc')::BOOLEAN THEN n.name END DESC,
    CASE WHEN NOT sqlc.arg('desc')::BOOLEAN THEN n.id END ASC,
    CASE WHEN sqlc.arg('desc')::BOOLEAN THEN n.id END DESC
LIMIT sqlc.arg(max_rows)::INTEGER OFFSET sqlc.arg(skip_rows)::INTEGER;

-- name: SelectEmbeddedCallNode :one
SELECT * FROM calls_nodes WHERE embedded;

-- name: SelectCallNodeForUpdate :one
SELECT * FROM calls_nodes WHERE id = $1 FOR UPDATE;

-- name: SelectCallNodesOfKind :many
--
-- The nodes of a kind, without their calls: those that may hold up a key
-- rotation.
--
SELECT * FROM calls_nodes WHERE kind = $1 ORDER BY name, id;

-- name: InsertCallNode :one
INSERT INTO calls_nodes (kind, name, url, turn_urls, region, capacity, state, from_init, key_hash)
VALUES (
    sqlc.arg(kind)::call_node_kind,
    sqlc.arg(name)::TEXT,
    sqlc.narg(url)::TEXT,
    sqlc.arg(turn_urls)::TEXT[],
    sqlc.narg(region)::TEXT,
    sqlc.arg(capacity)::INTEGER,
    sqlc.arg(state)::call_node_state,
    sqlc.arg(from_init)::BOOLEAN,
    sqlc.arg(key_hash)::BYTEA
)
RETURNING *;

-- name: UpdateCallNode :exec
--
-- Writes what an admin can change of a node. state_changed_at only moves
-- with the state.
--
UPDATE calls_nodes SET
    name             = sqlc.arg(name)::TEXT,
    url              = sqlc.narg(url)::TEXT,
    turn_urls        = sqlc.arg(turn_urls)::TEXT[],
    region           = sqlc.narg(region)::TEXT,
    capacity         = sqlc.arg(capacity)::INTEGER,
    state            = sqlc.arg(state)::call_node_state,
    state_changed_at = CASE
        WHEN state = sqlc.arg(state)::call_node_state THEN state_changed_at
        ELSE NOW()
    END
WHERE id = sqlc.arg(id)::UUID;

-- name: SetCallNodeKeys :exec
--
-- Replaces the hashes of a node's keys: the one it uses, and the one that
-- replaces it once used (NULL: none).
--
UPDATE calls_nodes SET
    key_hash      = sqlc.arg(key_hash)::BYTEA,
    next_key_hash = sqlc.narg(next_key_hash)::BYTEA
WHERE id = sqlc.arg(id)::UUID;

-- name: DeleteCallNode :exec
DELETE FROM calls_nodes WHERE id = $1;

-- name: CallNodeExists :one
--
-- Whether a node has this name or this key, in use or waiting to be.
--
SELECT EXISTS (
    SELECT 1 FROM calls_nodes
    WHERE NOT embedded
      AND (
          name = sqlc.arg(name)::TEXT
          OR key_hash = sqlc.arg(key_hash)::BYTEA
          OR next_key_hash = sqlc.arg(key_hash)::BYTEA
      )
);

-- name: SetCallNodesFromInit :exec
--
-- Marks the nodes with one of these names or keys as listed in
-- INIT_CALLS_NODES, and the others as not.
--
UPDATE calls_nodes SET from_init = NOT from_init
WHERE NOT embedded
  AND from_init <> (
      name = ANY(sqlc.arg(names)::TEXT[])
      OR key_hash = ANY(sqlc.arg(key_hashes)::BYTEA[])
      OR COALESCE(next_key_hash = ANY(sqlc.arg(key_hashes)::BYTEA[]), FALSE)
  );

-- name: LockCalls :exec
--
-- Waits for the lock of a name (as db.RunExclusive takes it, without
-- waiting), held until the end of the transaction.
--
SELECT PG_ADVISORY_XACT_LOCK(HASHTEXTEXTENDED(sqlc.arg(name)::TEXT, 0));

-- name: SelectCallKeys :many
--
-- The keys of a kind, the newest (the current one) first.
--
SELECT * FROM calls_keys WHERE kind = $1 ORDER BY created_at DESC, id DESC;

-- name: InsertCallKey :one
INSERT INTO calls_keys (id, kind, secret, public)
VALUES (
    sqlc.arg(id)::TEXT,
    sqlc.arg(kind)::call_key_kind,
    sqlc.arg(secret)::TEXT,
    sqlc.narg(public)::BYTEA
)
RETURNING *;

-- name: SetOlderCallKeysValidity :execrows
--
-- Gives an end to the keys of a kind that have none, but the current one.
--
UPDATE calls_keys SET valid_until = sqlc.arg(valid_until)::TIMESTAMPTZ
WHERE kind = sqlc.arg(kind)::call_key_kind AND id <> sqlc.arg(current)::TEXT AND valid_until IS NULL;

-- name: DeleteOlderCallKeys :execrows
--
-- Deletes the keys of a kind but the current one: all of them, or those
-- whose validity ended before a time.
--
DELETE FROM calls_keys
WHERE kind = sqlc.arg(kind)::call_key_kind AND id <> sqlc.arg(current)::TEXT
  AND (
      sqlc.narg(ended_before)::TIMESTAMPTZ IS NULL
      OR valid_until < sqlc.narg(ended_before)::TIMESTAMPTZ
  );
