-- +goose Up
-- +goose StatementBegin

-- A manifest's description became a text per locale ({"en_US": "..."}):
-- the stored manifests, approved and pending, get their plain text
-- description as their en_US one. An empty one is dropped, as manifests
-- now drop empty texts. Their digests stay: the next fetch of the
-- manifest compares to them, and differs anyway.
UPDATE integrations
SET manifest = CASE
                   WHEN manifest ->> 'description' = '' THEN manifest - 'description'
                   ELSE JSONB_SET(manifest, '{description}', JSONB_BUILD_OBJECT('en_US', manifest -> 'description'))
               END
WHERE JSONB_TYPEOF(manifest -> 'description') = 'string';

UPDATE integrations
SET pending_manifest = CASE
                           WHEN pending_manifest ->> 'description' = '' THEN pending_manifest - 'description'
                           ELSE JSONB_SET(pending_manifest, '{description}',
                                          JSONB_BUILD_OBJECT('en_US', pending_manifest -> 'description'))
                       END
WHERE JSONB_TYPEOF(pending_manifest -> 'description') = 'string';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- Back to a plain text description: the en_US one. The other locales,
-- and the fields the manifests got since, are lost to the old code,
-- which ignores them.
UPDATE integrations
SET manifest = JSONB_SET(manifest, '{description}', manifest -> 'description' -> 'en_US')
WHERE JSONB_TYPEOF(manifest -> 'description') = 'object'
  AND manifest -> 'description' ? 'en_US';

UPDATE integrations
SET manifest = manifest - 'description'
WHERE JSONB_TYPEOF(manifest -> 'description') = 'object';

UPDATE integrations
SET pending_manifest = JSONB_SET(pending_manifest, '{description}', pending_manifest -> 'description' -> 'en_US')
WHERE JSONB_TYPEOF(pending_manifest -> 'description') = 'object'
  AND pending_manifest -> 'description' ? 'en_US';

UPDATE integrations
SET pending_manifest = pending_manifest - 'description'
WHERE JSONB_TYPEOF(pending_manifest -> 'description') = 'object';

-- +goose StatementEnd
