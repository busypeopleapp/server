-- +goose Up
-- +goose StatementBegin

-- Internal documents back system-owned content (task descriptions,
-- comments, ...). They don't show up in user-facing document listings,
-- aren't counted against the per-workspace document quota, and
-- aren't surfaced in FTS results. The flag is immutable after create
-- — a document's lifecycle role doesn't switch mid-life.
ALTER TABLE documents ADD COLUMN internal BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE documents DROP COLUMN internal;
-- +goose StatementEnd
