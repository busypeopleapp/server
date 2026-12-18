-- +goose Up
-- +goose StatementBegin

-- External calendar sync (CalDAV and .ics feeds) became its own plan
-- feature, calendars_sync, out of calendars: plans that include calendars
-- keep their sync.
INSERT INTO plans_features (plan, feature)
SELECT plan, 'calendars_sync' FROM plans_features WHERE feature = 'calendars'
ON CONFLICT DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM plans_features WHERE feature = 'calendars_sync';
-- +goose StatementEnd
