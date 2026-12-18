-- +goose Up
-- +goose StatementBegin

-- Working hours of workspaces (internal/pkg/workhours/README.md). A row of
-- `workspaces_work_hours` tells a workspace set its own schedule: its
-- working ranges are then the rows of `workspaces_work_hours_ranges`, none
-- for a day not worked. Without it: Monday to Friday, 8:00 to 20:00. The
-- time zone and what is refused outside are workspace settings.
CREATE TABLE IF NOT EXISTS workspaces_work_hours
(
    workspace  UUID        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID        NULL
);

ALTER TABLE workspaces_work_hours ADD CONSTRAINT workspaces_work_hours_pk PRIMARY KEY (workspace);

ALTER TABLE workspaces_work_hours
    ADD CONSTRAINT workspaces_work_hours_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE workspaces_work_hours
    ADD CONSTRAINT workspaces_work_hours_updated_by_fk
        FOREIGN KEY (updated_by) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE SET NULL;

-- A working range of a week day (ISO: 1 = Monday ... 7 = Sunday), in local
-- time of the workspace; `ends_at` 24:00 ends it at midnight. The ranges of
-- a day do not overlap (app code).
CREATE TABLE IF NOT EXISTS workspaces_work_hours_ranges
(
    workspace UUID     NOT NULL,
    day       SMALLINT NOT NULL,
    starts_at TIME     NOT NULL,
    ends_at   TIME     NOT NULL
);

ALTER TABLE workspaces_work_hours_ranges
    ADD CONSTRAINT workspaces_work_hours_ranges_pk PRIMARY KEY (workspace, day, starts_at);

ALTER TABLE workspaces_work_hours_ranges
    ADD CONSTRAINT workspaces_work_hours_ranges_day_check CHECK (day BETWEEN 1 AND 7);
ALTER TABLE workspaces_work_hours_ranges
    ADD CONSTRAINT workspaces_work_hours_ranges_check CHECK (ends_at > starts_at);

ALTER TABLE workspaces_work_hours_ranges
    ADD CONSTRAINT workspaces_work_hours_ranges_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces_work_hours(workspace)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- The members the restrictions outside working hours do not apply to.
CREATE TABLE IF NOT EXISTS workspaces_work_hours_exempt
(
    workspace UUID NOT NULL,
    "user"    UUID NOT NULL
);

ALTER TABLE workspaces_work_hours_exempt
    ADD CONSTRAINT workspaces_work_hours_exempt_pk PRIMARY KEY (workspace, "user");

ALTER TABLE workspaces_work_hours_exempt
    ADD CONSTRAINT workspaces_work_hours_exempt_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE workspaces_work_hours_exempt
    ADD CONSTRAINT workspaces_work_hours_exempt_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS workspaces_work_hours_exempt;
DROP TABLE IF EXISTS workspaces_work_hours_ranges;
DROP TABLE IF EXISTS workspaces_work_hours;
-- +goose StatementEnd
