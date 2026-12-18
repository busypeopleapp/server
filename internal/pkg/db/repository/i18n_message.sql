-- name: SelectMessage :one
SELECT * FROM i18n_messages WHERE
  locale = $1
  AND domain = $2
  AND "message" = $3
  AND message_plural = $4;

-- name: SelectAllForLocale :many
SELECT * FROM i18n_messages WHERE locale = $1;

-- name: UpsertMessage :one
INSERT INTO i18n_messages
  (locale, domain, context, "message", message_plural, translations)
VALUES
  ($1, $2, $3, $4, $5, $6)

ON CONFLICT ON CONSTRAINT i18n_messages_message_unique DO UPDATE SET
    translations = EXCLUDED.translations

RETURNING *;
