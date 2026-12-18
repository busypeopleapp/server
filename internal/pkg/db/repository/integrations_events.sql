-- name: WorkspaceHasIntegrations :one
--
-- Whether a workspace has integrations in place: changes are only
-- published for integrations where one may hear of them.
--
SELECT EXISTS (SELECT 1 FROM integrations WHERE workspace = $1 AND removed_at IS NULL);

-- name: SelectListeningIntegrations :many
--
-- The integrations in place and set up in a workspace: those that may
-- receive its events.
--
SELECT * FROM integrations
WHERE workspace = $1 AND removed_at IS NULL AND state = 'active'
ORDER BY added_at ASC, id ASC;

-- name: SelectIntegrationActorKind :one
SELECT kind FROM users WHERE id = $1;

-- name: IntegrationBotSeesProject :one
--
-- Whether a bot sees a project of its workspace as a plain member does:
-- a public one, or a private one it is a member of.
--
SELECT EXISTS (
    SELECT 1 FROM projects p
    WHERE p.id = sqlc.arg(project)::UUID
      AND p.workspace = sqlc.arg(workspace)::UUID
      AND (NOT p.private OR EXISTS (
          SELECT 1 FROM projects_members up WHERE up.project = p.id AND up."user" = sqlc.arg(bot)::UUID
      ))
);

-- name: IntegrationBotSeesChat :one
--
-- Whether a bot reads a chat: it is a member, and the chat is not
-- end-to-end encrypted (private).
--
SELECT EXISTS (
    SELECT 1 FROM chats c
      JOIN chats_members m ON m.workspace = c.workspace AND m.chat = c.id AND m."user" = sqlc.arg(bot)::UUID
    WHERE c.workspace = sqlc.arg(workspace)::UUID
      AND c.id = sqlc.arg(chat)::UUID
      AND c.visibility <> 'private'
);

-- name: IntegrationChatIsPrivate :one
SELECT visibility = 'private' FROM chats
WHERE workspace = sqlc.arg(workspace)::UUID AND id = sqlc.arg(chat)::UUID;

-- name: SelectIntegrationTask :one
--
-- A task as an event carries it.
--
SELECT id, project, number, parent_task, name, assignee, status, milestone, sprint, due_date,
       completed_at, closed, archived_at, created_by, created_at, updated_at
FROM tasks
WHERE id = $1;

-- name: LockIntegrationForEvents :exec
--
-- Holds an integration's row until the transaction ends, so its events
-- commit in the order of their ids.
--
SELECT id FROM integrations WHERE id = $1 FOR NO KEY UPDATE;

-- name: InsertIntegrationEvent :one
--
-- Stores an event for an integration, its id (UUIDv7) taken by the
-- database and set in the payload; nothing when the same message already
-- gave it (no row). Taken under [LockIntegrationForEvents], the ids of an
-- integration's events increase in the order they commit.
--
WITH n AS (SELECT uuidv7() AS id)
INSERT INTO integrations_events (id, integration, workspace, event_type, payload, source)
SELECT
    n.id,
    sqlc.arg(integration)::UUID,
    sqlc.arg(workspace)::UUID,
    sqlc.arg(event_type)::TEXT,
    jsonb_set(sqlc.arg(payload)::JSONB, '{id}', TO_JSONB(n.id::TEXT)),
    sqlc.narg(source)::UUID
FROM n
ON CONFLICT DO NOTHING
RETURNING id;

-- name: InsertIntegrationDelivery :exec
INSERT INTO integrations_deliveries (event, integration) VALUES (sqlc.arg(event)::UUID, sqlc.arg(integration)::UUID);

-- name: DropIntegrationBacklog :execrows
--
-- Drops the oldest deliveries waiting for an integration past the
-- `keep` newest.
--
UPDATE integrations_deliveries SET
    state          = 'dropped',
    dropped_reason = 'backlog'
WHERE event IN (
    SELECT d.event FROM integrations_deliveries d
    WHERE d.integration = sqlc.arg(integration)::UUID AND d.state = 'pending'
    ORDER BY d.event DESC
    OFFSET sqlc.arg(keep)::INTEGER
);

-- name: ClaimIntegrationDeliveries :many
--
-- Claims the deliveries due, at most `per_integration` per integration
-- and `max` in all, oldest first, leaving out the integrations `busy`
-- (being delivered to) and those paused (but a removed one's last
-- event): their next attempt moves to `lease_until`, so no other worker
-- takes them meanwhile.
--
WITH due AS (
    SELECT d.event, d.integration, d.next_attempt_at
    FROM integrations_deliveries d
      JOIN integrations i ON i.id = d.integration
      LEFT JOIN integrations_webhooks w ON w.integration = d.integration
    WHERE d.state = 'pending'
      AND d.next_attempt_at <= NOW()
      AND NOT (d.integration = ANY(sqlc.arg(busy)::UUID[]))
      AND (w.paused_at IS NULL OR i.removed_at IS NOT NULL)
    ORDER BY d.next_attempt_at ASC
    LIMIT sqlc.arg(scan)::INTEGER
    FOR UPDATE OF d SKIP LOCKED
), ranked AS (
    SELECT event, ROW_NUMBER() OVER (PARTITION BY integration ORDER BY next_attempt_at, event) AS rank
    FROM due
), picked AS (
    SELECT event FROM ranked WHERE rank <= sqlc.arg(per_integration)::INTEGER
    ORDER BY rank
    LIMIT sqlc.arg(max)::INTEGER
)
UPDATE integrations_deliveries d SET next_attempt_at = sqlc.arg(lease_until)::TIMESTAMPTZ
FROM picked, integrations_events e
WHERE d.event = picked.event AND e.id = d.event
RETURNING d.event, d.integration, d.attempts, d.created_at, e.event_type, e.payload;

-- name: SelectOldestPendingDelivery :one
--
-- The oldest delivery waiting for an integration, to probe it with.
--
SELECT d.event, d.integration, d.attempts, d.created_at, e.event_type, e.payload
FROM integrations_deliveries d
  JOIN integrations_events e ON e.id = d.event
WHERE d.integration = $1 AND d.state = 'pending'
ORDER BY d.event ASC
LIMIT 1;

-- name: SetIntegrationDeliveryDone :exec
UPDATE integrations_deliveries SET
    state           = 'delivered',
    attempts        = attempts + 1,
    last_attempt_at = NOW(),
    last_status     = sqlc.arg(status)::INTEGER,
    last_error      = NULL,
    delivered_at    = NOW()
WHERE event = sqlc.arg(event)::UUID;

-- name: SetIntegrationDeliveryFailed :exec
--
-- Records a failed attempt and when to try again.
--
UPDATE integrations_deliveries SET
    attempts        = attempts + 1,
    last_attempt_at = NOW(),
    last_status     = sqlc.narg(status)::INTEGER,
    last_error      = sqlc.narg(error)::TEXT,
    next_attempt_at = sqlc.arg(next_attempt_at)::TIMESTAMPTZ
WHERE event = sqlc.arg(event)::UUID AND state = 'pending';

-- name: DropIntegrationDelivery :exec
--
-- Gives a delivery up, after an attempt when `attempted`.
--
UPDATE integrations_deliveries SET
    state           = 'dropped',
    dropped_reason  = sqlc.arg(reason)::TEXT,
    attempts        = attempts + CASE WHEN sqlc.arg(attempted)::BOOLEAN THEN 1 ELSE 0 END,
    last_attempt_at = CASE WHEN sqlc.arg(attempted)::BOOLEAN THEN NOW() ELSE last_attempt_at END,
    last_status     = COALESCE(sqlc.narg(status)::INTEGER, last_status),
    last_error      = COALESCE(sqlc.narg(error)::TEXT, last_error)
WHERE event = sqlc.arg(event)::UUID AND state = 'pending';

-- name: PostponeIntegrationDelivery :exec
--
-- Moves a delivery's next attempt without counting one (integrations
-- off, the integration not set up).
--
UPDATE integrations_deliveries SET next_attempt_at = sqlc.arg(next_attempt_at)::TIMESTAMPTZ
WHERE event = sqlc.arg(event)::UUID AND state = 'pending';

-- name: DropIntegrationDeliveries :execrows
--
-- Gives up every delivery waiting for an integration but `keep_event`.
--
UPDATE integrations_deliveries SET
    state          = 'dropped',
    dropped_reason = sqlc.arg(reason)::TEXT
WHERE integration = sqlc.arg(integration)::UUID
  AND state = 'pending'
  AND event <> sqlc.arg(keep_event)::UUID;

-- name: RescheduleIntegrationDeliveries :execrows
--
-- Makes every delivery waiting for an integration due now.
--
UPDATE integrations_deliveries SET next_attempt_at = NOW()
WHERE integration = $1 AND state = 'pending';

-- name: SetIntegrationWebhookFailing :one
--
-- Records a failure: the webhook is failing since the first failure
-- after a success.
--
INSERT INTO integrations_webhooks (integration, failing_since)
VALUES (sqlc.arg(integration)::UUID, NOW())
ON CONFLICT (integration) DO UPDATE SET
    failing_since = COALESCE(integrations_webhooks.failing_since, NOW()),
    updated_at    = NOW()
RETURNING *;

-- name: PauseIntegrationWebhook :one
--
-- Pauses a webhook failing since `before` or longer; no row when it is
-- already paused or failing for less.
--
UPDATE integrations_webhooks SET
    paused_at  = NOW(),
    probe_at   = sqlc.arg(probe_at)::TIMESTAMPTZ,
    updated_at = NOW()
WHERE integration = sqlc.arg(integration)::UUID
  AND paused_at IS NULL
  AND failing_since <= sqlc.arg(before)::TIMESTAMPTZ
RETURNING *;

-- name: ClearIntegrationWebhook :one
--
-- The webhook answered, or an admin resumed it: healthy again. No row
-- when it was already.
--
DELETE FROM integrations_webhooks WHERE integration = $1 RETURNING *;

-- name: ClaimIntegrationProbes :many
--
-- The paused webhooks due a probe, at most `max`; their next probe
-- moves to `next`, so one worker probes each.
--
UPDATE integrations_webhooks SET probe_at = sqlc.arg(next)::TIMESTAMPTZ
WHERE integration IN (
    SELECT w.integration FROM integrations_webhooks w
    WHERE w.paused_at IS NOT NULL AND w.probe_at <= NOW()
    ORDER BY w.probe_at ASC
    LIMIT sqlc.arg(max)::INTEGER
    FOR UPDATE SKIP LOCKED
)
RETURNING integration;

-- name: SelectIntegrationWebhooks :many
--
-- The webhook health of some integrations: failing and paused times,
-- deliveries waiting and dropped from the backlog. Integrations without
-- a row are healthy.
--
SELECT i.id AS integration,
       w.failing_since,
       w.paused_at,
       (SELECT COUNT(1) FROM integrations_deliveries d
        WHERE d.integration = i.id AND d.state = 'pending')::BIGINT AS pending,
       (SELECT COUNT(1) FROM integrations_deliveries d
        WHERE d.integration = i.id AND d.state = 'dropped' AND d.dropped_reason = 'backlog')::BIGINT AS dropped
FROM integrations i
  LEFT JOIN integrations_webhooks w ON w.integration = i.id
WHERE i.id = ANY(sqlc.arg(ids)::UUID[]);

-- name: SelectIntegrationDeliveries :many
--
-- An integration's delivery log, newest event first, with the total.
--
SELECT d.event, e.event_type, d.state, d.attempts, d.next_attempt_at, d.last_attempt_at, d.last_status,
       d.last_error, d.dropped_reason, d.delivered_at, d.created_at,
       COUNT(1) OVER () AS full_count
FROM integrations_deliveries d
  JOIN integrations_events e ON e.id = d.event
WHERE d.integration = sqlc.arg(integration)::UUID
ORDER BY d.event DESC
LIMIT sqlc.arg(max)::INTEGER OFFSET sqlc.arg(skip)::INTEGER;

-- name: DeleteExpiredIntegrationEvents :execrows
--
-- Deletes at most `max` events created before `before`, with their
-- deliveries.
--
DELETE FROM integrations_events WHERE id IN (
    SELECT id FROM integrations_events WHERE created_at < sqlc.arg(before)::TIMESTAMPTZ LIMIT sqlc.arg(max)::INTEGER
);

-- name: SelectIntegrationEventsAfter :many
--
-- An integration's events after `after`, in the order of their ids: what
-- its realtime sockets catch up on, and receive live.
--
SELECT id, payload FROM integrations_events
WHERE integration = sqlc.arg(integration)::UUID AND id > sqlc.arg(after)::UUID
ORDER BY id ASC
LIMIT sqlc.arg(max)::INTEGER;

-- name: SelectLastIntegrationEventID :many
--
-- The id of an integration's last event stored, none without one: a
-- realtime socket opened without a last event id starts after it.
--
SELECT id FROM integrations_events
WHERE integration = sqlc.arg(integration)::UUID
ORDER BY id DESC
LIMIT 1;

-- name: IntegrationEventExists :one
--
-- Whether an event of an integration is still stored: a realtime socket
-- catches up from it only then.
--
SELECT EXISTS (
    SELECT 1 FROM integrations_events
    WHERE integration = sqlc.arg(integration)::UUID AND id = sqlc.arg(id)::UUID
);
