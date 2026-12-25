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

-- name: SelectCallNode :one
SELECT * FROM calls_nodes WHERE id = $1;

-- name: SelectCallNodeByKey :one
--
-- The node of a key, in use or waiting to be.
--
SELECT * FROM calls_nodes
WHERE key_hash = sqlc.arg(key_hash)::BYTEA OR next_key_hash = sqlc.arg(key_hash)::BYTEA;

-- name: ConnectCallNode :exec
--
-- Writes the connection of a node: the key it used, its session (which
-- replaces any other), its process and what it told.
--
UPDATE calls_nodes SET
    key_hash         = sqlc.narg(key_hash)::BYTEA,
    next_key_hash    = sqlc.narg(next_key_hash)::BYTEA,
    "session"        = sqlc.arg('session')::UUID,
    boot_id          = sqlc.arg(boot_id)::UUID,
    previous_boot_id = sqlc.narg(previous_boot_id)::UUID,
    key_conflict_at  = COALESCE(sqlc.narg(key_conflict_at)::TIMESTAMPTZ, key_conflict_at),
    status           = sqlc.arg(status)::JSONB,
    last_seen_at     = NOW(),
    down_since       = NULL
WHERE id = sqlc.arg(id)::UUID;

-- name: SaveCallNodeLoad :execrows
--
-- Saves the load of a node, a sign of life. No row when another connection
-- replaced this session, or the node is gone.
--
UPDATE calls_nodes SET
    status       = JSONB_SET(status, '{load}', sqlc.arg(load)::JSONB),
    last_seen_at = NOW(),
    down_since   = NULL
WHERE id = sqlc.arg(id)::UUID AND "session" = sqlc.arg('session')::UUID;

-- name: SetCallNodeAckedKey :exec
--
-- Saves the newest key a node holds.
--
UPDATE calls_nodes SET acked_key = sqlc.narg(acked_key)::TEXT
WHERE id = sqlc.arg(id)::UUID AND "session" = sqlc.arg('session')::UUID;

-- name: SelectCallOfNode :one
--
-- A call placed on a node, ongoing or not.
--
SELECT workspace, id, chat, ended_at, end_reason FROM chats_calls
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(id)::UUID AND node = sqlc.arg(node)::UUID;

-- name: SelectCallsOfNode :many
--
-- Those of a list of calls that are placed on a node, ended or not.
--
SELECT workspace, id, chat, ended_at, end_reason FROM chats_calls
WHERE node = sqlc.arg(node)::UUID
  AND workspace = ANY(sqlc.arg(workspaces)::UUID[]) AND id = ANY(sqlc.arg(calls)::UUID[]);

-- name: SelectCallDevicesOfNode :many
--
-- The devices in the calls going on on a node: the members', and the guests'
-- (`external`, whose `user` is the guest).
--
SELECT c.workspace, c.id AS "call", c.chat, p."user", p.device, p.joined_at, FALSE::BOOLEAN AS external
FROM chats_calls c
JOIN chats_calls_participants p ON p.workspace = c.workspace AND p."call" = c.id AND p.left_at IS NULL
WHERE c.node = sqlc.arg(node)::UUID AND c.ended_at IS NULL
UNION ALL
SELECT c.workspace, c.id, c.chat, g.guest, g.device, g.joined_at, TRUE
FROM chats_calls c
JOIN chats_calls_guests g ON g.workspace = c.workspace AND g."call" = c.id AND g.left_at IS NULL
WHERE c.node = sqlc.arg(node)::UUID AND c.ended_at IS NULL;

-- name: PlaceCall :one
--
-- The SFU of a new call, with its devices: the embedded one when it is up,
-- otherwise the least loaded of those active and up (devices over capacity),
-- otherwise the one seen last of those active and down. Up: seen after
-- @up_since. Never one that did not connect, is draining, or has been down
-- since before @lost_before.
--
-- Its row is locked until the end of the transaction, for no admin to drain
-- or delete it meanwhile: a row changed while waiting for its lock is
-- checked again, and the next one is taken when it no longer fits.
--
SELECT n.id, n.name, n.capacity, d.devices
FROM calls_nodes n
CROSS JOIN LATERAL (
    SELECT (
        (
            SELECT COUNT(1) FROM chats_calls c
            JOIN chats_calls_participants p ON p.workspace = c.workspace AND p."call" = c.id AND p.left_at IS NULL
            WHERE c.node = n.id AND c.ended_at IS NULL
        ) + (
            SELECT COUNT(1) FROM chats_calls c
            JOIN chats_calls_guests g ON g.workspace = c.workspace AND g."call" = c.id AND g.left_at IS NULL
            WHERE c.node = n.id AND c.ended_at IS NULL
        )
    )::BIGINT AS devices
) d
WHERE n.kind = 'sfu'
  AND (n.embedded OR n.state = 'active')
  AND n.last_seen_at IS NOT NULL
  AND (n.down_since IS NULL OR n.down_since > sqlc.arg(lost_before)::TIMESTAMPTZ)
ORDER BY
    (n.down_since IS NULL AND n.last_seen_at > sqlc.arg(up_since)::TIMESTAMPTZ) DESC,
    (n.embedded AND n.down_since IS NULL AND n.last_seen_at > sqlc.arg(up_since)::TIMESTAMPTZ) DESC,
    CASE
        WHEN n.down_since IS NULL AND n.last_seen_at > sqlc.arg(up_since)::TIMESTAMPTZ
            THEN d.devices::DOUBLE PRECISION / n.capacity
    END,
    CASE WHEN n.down_since IS NULL AND n.last_seen_at > sqlc.arg(up_since)::TIMESTAMPTZ THEN n.id END,
    n.last_seen_at DESC
LIMIT 1
FOR SHARE OF n;

-- name: SFUExists :one
--
-- Whether an SFU is registered, whatever its state.
--
SELECT EXISTS (SELECT 1 FROM calls_nodes WHERE kind = 'sfu');

-- name: SelectOngoingCallsOfNode :many
SELECT workspace, id FROM chats_calls
WHERE node = sqlc.arg(node)::UUID AND ended_at IS NULL
ORDER BY started_at, id;

-- name: SaveEmbeddedCallNode :one
--
-- Registers the SFU embedded in the API server, or updates it.
--
INSERT INTO calls_nodes (kind, name, embedded, url, capacity)
VALUES ('sfu', sqlc.arg(name)::TEXT, TRUE, sqlc.arg(url)::TEXT, sqlc.arg(capacity)::INTEGER)
ON CONFLICT (embedded) WHERE embedded DO UPDATE SET
    name     = EXCLUDED.name,
    url      = EXCLUDED.url,
    capacity = EXCLUDED.capacity
RETURNING id;

-- name: SelectConnectedCallNodesForUpdate :many
--
-- The nodes that connected once, whose health is checked.
--
SELECT * FROM calls_nodes WHERE last_seen_at IS NOT NULL ORDER BY id FOR UPDATE;

-- name: SetCallNodeHealth :exec
--
-- Writes the result of a check: since when a node is down (NULL: it is up),
-- and when it was checked.
--
UPDATE calls_nodes SET
    down_since        = sqlc.narg(down_since)::TIMESTAMPTZ,
    health_checked_at = sqlc.arg(health_checked_at)::TIMESTAMPTZ
WHERE id = sqlc.arg(id)::UUID;
