-- +goose Up
-- +goose StatementBegin
CREATE TYPE file_variant_kind AS ENUM (
    'thumbnail'
);

CREATE TABLE IF NOT EXISTS files_variants
(
    id             UUID                NOT NULL DEFAULT uuidv7(),
    file           UUID                NOT NULL,
    kind           file_variant_kind   NOT NULL,
    width          INTEGER             NOT NULL,
    height         INTEGER             NOT NULL,
    mime_type      VARCHAR(255)        NOT NULL,
    size_bytes     BIGINT              NOT NULL DEFAULT 0,
    "path"         TEXT                NOT NULL,
    created_at     TIMESTAMPTZ         NOT NULL DEFAULT NOW()
);

ALTER TABLE files_variants ADD CONSTRAINT files_variants_pk PRIMARY KEY (id);
ALTER TABLE files_variants ADD CONSTRAINT files_variants_width_check CHECK (width > 0);
ALTER TABLE files_variants ADD CONSTRAINT files_variants_height_check CHECK (height > 0);
ALTER TABLE files_variants ADD CONSTRAINT files_variants_size_bytes_check CHECK (size_bytes >= 0);

ALTER TABLE files_variants
    ADD CONSTRAINT files_variants_file_fk
        FOREIGN KEY (file) REFERENCES files(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- One variant per (file, kind, width): re-running thumbnail generation
-- for an already-processed file cannot duplicate rows.
ALTER TABLE files_variants
    ADD CONSTRAINT files_variants_file_kind_width_unique UNIQUE (file, kind, width);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS files_variants;
DROP TYPE IF EXISTS file_variant_kind;
-- +goose StatementEnd
