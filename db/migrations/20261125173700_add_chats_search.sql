-- +goose Up
-- +goose StatementBegin

-- Message search (see internal/pkg/chats/README.md): Postgres full text,
-- language-neutral ('simple' configuration, no stemming) over unaccented
-- text, so it behaves the same in any language and in mixed workspaces.

-- unaccent() is only STABLE (its dictionary could change), which indexes
-- refuse: this wrapper pins the dictionary and is declared IMMUTABLE, the
-- usual way to index unaccented text.
CREATE OR REPLACE FUNCTION chats_search_text(t TEXT) RETURNS TEXT
    LANGUAGE SQL IMMUTABLE PARALLEL SAFE STRICT
AS $$
    SELECT public.unaccent('public.unaccent'::REGDICTIONARY, t)
$$;

-- Index builds run with a restricted search_path (Postgres 17+): these
-- functions qualify what they call.
--
-- The searchable text of a message: text messages that are not deleted
-- (deleted content is kept for governance, never found). Private chats
-- carry ciphertext, no body. Searches call it with the same arguments so
-- the expression index below applies; no column is stored, message rows
-- stay as they are.
CREATE OR REPLACE FUNCTION chats_message_search(
    kind chat_message_kind,
    body TEXT,
    deleted_at TIMESTAMPTZ
) RETURNS TSVECTOR
    LANGUAGE SQL IMMUTABLE PARALLEL SAFE
AS $$
    SELECT CASE WHEN kind = 'text' AND deleted_at IS NULL AND body IS NOT NULL
        THEN to_tsvector('pg_catalog.simple'::REGCONFIG, public.chats_search_text(body))
    END
$$;

CREATE INDEX IF NOT EXISTS chats_messages_search_index
    ON chats_messages USING GIN (chats_message_search(kind, body, deleted_at));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS chats_messages_search_index;
DROP FUNCTION IF EXISTS chats_message_search(chat_message_kind, TEXT, TIMESTAMPTZ);
DROP FUNCTION IF EXISTS chats_search_text(TEXT);
-- +goose StatementEnd
