-- +goose Up
-- +goose StatementBegin

-- Task search (internal/pkg/projects/README.md): full text over a task's
-- title and its description, language-neutral like the other searches, and
-- blind to case and accents. The `simple` configuration with `unaccent`
-- first folds accents in both texts and queries, and ts_headline() with it
-- marks the words found in the text as written, accents kept.
CREATE TEXT SEARCH CONFIGURATION search_unaccent (COPY = pg_catalog.simple);

ALTER TEXT SEARCH CONFIGURATION search_unaccent
    ALTER MAPPING FOR hword, hword_part, word WITH public.unaccent, pg_catalog.simple;

-- Only pages have a name: descriptions and comment bodies were named after
-- their profile (`task_description`...), a word every one of them held.
UPDATE documents SET name = '' WHERE profile <> 'page' AND name <> '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE documents SET name = profile::TEXT WHERE profile <> 'page' AND name = '';

DROP TEXT SEARCH CONFIGURATION IF EXISTS search_unaccent;
-- +goose StatementEnd
