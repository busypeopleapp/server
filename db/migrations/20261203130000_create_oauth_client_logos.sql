-- +goose Up
-- +goose StatementBegin

-- The logo of an OAuth client, served by the API at
-- /oauth/clients/<client>/logo so the web app never loads it from the
-- client's host. See internal/pkg/oauth/README.md.
--
-- `source` is what the last fetch started from: the client's `logo_uri`, or
-- its `client_uri` whose favicon stands in for it. A fetch happens when
-- there is no row, when `source` no longer matches the client, or once
-- `fetched_at` (the last attempt, whether it worked or not) is a day old.
-- A failed fetch only moves `source` and `fetched_at`, keeping the image it
-- had. `image` is a PNG of at most 256 px, `image_hash` the hex SHA-256 of
-- it, its `content_type` image/png: all three are NULL until a fetch works.
CREATE TABLE IF NOT EXISTS oauth_client_logos
(
    client       UUID        NOT NULL,
    source       TEXT        NOT NULL,
    image        BYTEA       NULL,
    content_type TEXT        NULL,
    image_hash   TEXT        NULL,
    fetched_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE oauth_client_logos ADD CONSTRAINT oauth_client_logos_pk PRIMARY KEY (client);
ALTER TABLE oauth_client_logos
    ADD CONSTRAINT oauth_client_logos_client_fk
        FOREIGN KEY (client) REFERENCES oauth_clients(id)
            ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE oauth_client_logos
    ADD CONSTRAINT oauth_client_logos_image_check
        CHECK ((image IS NULL) = (content_type IS NULL) AND (image IS NULL) = (image_hash IS NULL));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS oauth_client_logos;
-- +goose StatementEnd
