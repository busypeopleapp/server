-- +goose Up
-- +goose StatementBegin

-- What a plan includes (internal/pkg/plans/README.md): its features (a
-- row per feature included, e.g. chats, calendars), and limits on
-- workspace settings (a row per limited setting group, e.g. group_members),
-- next to its usage limits (plans columns). A workspace without a plan has
-- every feature and no limit.
CREATE TABLE IF NOT EXISTS plans_features
(
    plan    UUID NOT NULL,
    feature TEXT NOT NULL
);

ALTER TABLE plans_features ADD CONSTRAINT plans_features_pk PRIMARY KEY (plan, feature);

ALTER TABLE plans_features
    ADD CONSTRAINT plans_features_plan_fk
        FOREIGN KEY (plan) REFERENCES plans(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE TABLE IF NOT EXISTS plans_limits
(
    plan  UUID   NOT NULL,
    "key" TEXT   NOT NULL,
    value BIGINT NOT NULL CHECK (value >= 0)
);

ALTER TABLE plans_limits ADD CONSTRAINT plans_limits_pk PRIMARY KEY (plan, "key");

ALTER TABLE plans_limits
    ADD CONSTRAINT plans_limits_plan_fk
        FOREIGN KEY (plan) REFERENCES plans(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- Existing plans keep everything they allowed: every feature.
INSERT INTO plans_features (plan, feature)
SELECT p.id, f.feature FROM plans p CROSS JOIN (VALUES ('chats'), ('calendars')) AS f(feature)
ON CONFLICT DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS plans_limits;
DROP TABLE IF EXISTS plans_features;
-- +goose StatementEnd
