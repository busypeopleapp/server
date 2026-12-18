-- name: SelectMail :one
SELECT * FROM mails WHERE id = $1;

-- name: InsertMail :one
INSERT INTO mails
(
    recipient,      -- $1
    workspace,      -- $2
    "subject",      -- $3
	  "data",         -- $4
	  expires_at,     -- $5
	  address         -- $6
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: SelectMailsToSend :many
SELECT * FROM mails
WHERE
  sent_at IS NULL
AND
  fatal IS FALSE
AND
  expires_at > NOW()
ORDER BY retries, created_at
LIMIT $1
FOR UPDATE;

-- name: UpdateMailSent :exec
UPDATE mails SET sent_at = NOW() WHERE id = $1;

-- name: UpdateMailRetry :exec
UPDATE mails SET retries = retries + 1 WHERE id = $1;

-- name: UpdateMailFatal :exec
UPDATE mails SET fatal = TRUE WHERE id = $1;

-- name: DeleteMailToAddress :exec
--
-- Forgets a mail to someone without an account once it was sent or given
-- up: it holds their address and their links.
--
DELETE FROM mails WHERE id = $1 AND address IS NOT NULL;

-- name: DeleteExpiredMailsToAddresses :exec
--
-- Forgets the mails to people without an account that expired unsent, an
-- hour later: SelectMailsBacklog counts them until then.
--
DELETE FROM mails WHERE address IS NOT NULL AND expires_at < NOW() - INTERVAL '1 hour';

-- name: SelectMailsBacklog :one
--
-- How many mails wait to be sent, for how long the oldest has, in seconds
-- (0 when none), and how many expired unsent in the last hour: the mail
-- outbox's backlog, for metrics.
--
SELECT COUNT(1) FILTER (WHERE expires_at > NOW())::BIGINT AS pending,
    COALESCE(EXTRACT(EPOCH FROM NOW() - MIN(created_at) FILTER (WHERE expires_at > NOW())), 0)::FLOAT8
        AS oldest_seconds,
    COUNT(1) FILTER (WHERE expires_at <= NOW())::BIGINT AS expired_last_hour
FROM mails
WHERE sent_at IS NULL AND fatal IS FALSE AND expires_at > NOW() - INTERVAL '1 hour';
