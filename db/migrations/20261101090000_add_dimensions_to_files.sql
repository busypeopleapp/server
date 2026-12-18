-- +goose Up
-- +goose StatementBegin
-- Pixel dimensions of the original image, read from its header while the
-- bytes stream in. NULL for anything that is not a decodable image.
ALTER TABLE files ADD COLUMN width INTEGER NULL;
ALTER TABLE files ADD COLUMN height INTEGER NULL;

ALTER TABLE files ADD CONSTRAINT files_width_check CHECK (width IS NULL OR width > 0);
ALTER TABLE files ADD CONSTRAINT files_height_check CHECK (height IS NULL OR height > 0);

-- Both or neither: a half-known size is useless to a layout engine.
ALTER TABLE files
    ADD CONSTRAINT files_dimensions_check
        CHECK ((width IS NULL) = (height IS NULL));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_dimensions_check;
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_height_check;
ALTER TABLE files DROP CONSTRAINT IF EXISTS files_width_check;
ALTER TABLE files DROP COLUMN IF EXISTS height;
ALTER TABLE files DROP COLUMN IF EXISTS width;
-- +goose StatementEnd
