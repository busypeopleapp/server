-- name: InsertOutbox :one
INSERT INTO outbox
(
  id,                 -- $1
  created_at,         -- $2
  channel,            -- $3
  priority,           -- $4
  "type",             -- $5
	"data",             -- $6
  correlation_id,     -- $7
  routing_key         -- $8
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: NotifyOutbox :exec
--
-- Wakes the outbox processors. Postgres delivers the notification when the
-- transaction commits (right away without one), so a message written in a
-- transaction goes out as soon as it is visible, without waiting for the
-- processors' next tick.
--
SELECT pg_notify('broker_outbox', '');

-- name: SelectOutboxToSend :many
--
-- SKIP LOCKED: processors woken together share the pending messages
-- instead of queueing behind each other. A message the broker refused
-- waits until its retry_at.
--
SELECT * FROM outbox
WHERE published_at IS NULL AND fatal IS FALSE
  AND (retry_at IS NULL OR retry_at <= NOW())
ORDER BY priority, retries, created_at
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: SelectOutboxByIDsToSend :many
--
-- The given messages that are still to send, for a flush right after
-- the publishing transaction committed. Rows locked by the outbox
-- processor are skipped: it sends them itself.
--
SELECT * FROM outbox
WHERE id = ANY(sqlc.arg(ids)::UUID[]) AND published_at IS NULL AND fatal IS FALSE
ORDER BY priority, created_at
FOR UPDATE SKIP LOCKED;

-- name: UpdateOutboxPublished :exec
UPDATE outbox SET published_at = NOW() WHERE id = $1;

-- name: UpdateOutboxRetry :exec
--
-- Counts an attempt the broker refused, the next one after a delay. Not
-- for a broker that cannot be reached: the message then just waits.
--
UPDATE outbox
SET retries = retries + 1,
    retry_at = NOW() + MAKE_INTERVAL(secs => sqlc.arg(delay_seconds)::FLOAT8)
WHERE id = sqlc.arg(id);

-- name: UpdateOutboxFatal :exec
UPDATE outbox SET fatal = TRUE WHERE id = $1;

-- name: DeleteOutboxBefore :execrows
--
-- Retention sweep — drops outbox rows that are no longer useful:
-- successfully `published_at` ones (downstream consumers have seen
-- them) and `fatal` ones (the broker refused them for good). Rows
-- still in-flight (published_at IS NULL AND fatal IS FALSE) are
-- preserved regardless of age: an outage of the broker, however long,
-- makes none fatal, so they leave once it is back.
--
DELETE FROM outbox
WHERE created_at < $1
  AND (published_at IS NOT NULL OR fatal IS TRUE);

-- name: SelectOutboxBacklog :one
--
-- How many messages wait to be sent, and for how long the oldest has, in
-- seconds (0 when none): the outbox's backlog, for metrics.
--
SELECT COUNT(1)::BIGINT AS pending,
    COALESCE(EXTRACT(EPOCH FROM NOW() - MIN(created_at)), 0)::FLOAT8 AS oldest_seconds
FROM outbox
WHERE published_at IS NULL AND fatal IS FALSE;
