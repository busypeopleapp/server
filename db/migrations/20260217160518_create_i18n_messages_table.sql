-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS i18n_messages
(
    id                     UUID                NOT NULL DEFAULT uuidv7(),
    locale                 locale              NOT NULL,
    domain                 VARCHAR(255)        NULL,
    context                TEXT                NULL,
    "message"              TEXT                NOT NULL,
    message_plural         TEXT                NULL,
    translations           TEXT[]              NOT NULL
);

ALTER TABLE i18n_messages ADD CONSTRAINT i18n_messages_pk PRIMARY KEY (id);

CREATE UNIQUE INDEX IF NOT EXISTS i18n_messages_message_unique ON
  i18n_messages(locale, domain, context, "message", message_plural);

CREATE INDEX IF NOT EXISTS i18n_messages_locale_index ON i18n_messages(locale);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS i18n_messages;
-- +goose StatementEnd
