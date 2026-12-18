-- Member searches (workspace and project members) match each word of the
-- text inside first name, last name, email or nickname, case- and
-- accent-insensitive, and rank first the members where a word starts a
-- field or a word within it.

-- +goose Up
-- +goose StatementBegin
-- search_fold is text as searches compare it: lowercase, without accents.
-- unaccent() is only STABLE; this wrapper pins its dictionary and is
-- declared IMMUTABLE, like chats_search_text.
CREATE OR REPLACE FUNCTION search_fold(t TEXT) RETURNS TEXT
    LANGUAGE SQL IMMUTABLE PARALLEL SAFE STRICT
AS $$
    SELECT lower(public.unaccent('public.unaccent'::REGDICTIONARY, t))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- search_words_match tells whether every word is found inside at least one
-- of the fields (NULL fields are skipped), folded.
CREATE OR REPLACE FUNCTION search_words_match(fields TEXT[], words TEXT[]) RETURNS BOOLEAN
    LANGUAGE SQL IMMUTABLE PARALLEL SAFE
AS $$
    SELECT NOT EXISTS (
        SELECT 1 FROM unnest(words) AS w(word)
        WHERE NOT EXISTS (
            SELECT 1 FROM unnest(fields) AS f(field)
            WHERE f.field IS NOT NULL AND strpos(public.search_fold(f.field), public.search_fold(w.word)) > 0
        )
    )
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- search_words_start tells whether a word starts one of the fields, or a
-- word within it (after a character that is not a letter or a digit),
-- folded. Patterns are the words escaped for regular expressions.
CREATE OR REPLACE FUNCTION search_words_start(fields TEXT[], patterns TEXT[]) RETURNS BOOLEAN
    LANGUAGE SQL IMMUTABLE PARALLEL SAFE
AS $$
    SELECT EXISTS (
        SELECT 1 FROM unnest(patterns) AS p(pattern), unnest(fields) AS f(field)
        WHERE f.field IS NOT NULL
          AND public.search_fold(f.field) ~ ('(^|[^[:alnum:]])' || public.search_fold(p.pattern))
    )
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS search_words_start(TEXT[], TEXT[]);
DROP FUNCTION IF EXISTS search_words_match(TEXT[], TEXT[]);
DROP FUNCTION IF EXISTS search_fold(TEXT);
-- +goose StatementEnd
