-- +goose Up
-- +goose StatementBegin
-- A member's "Get set up" checklist in a workspace (internal/pkg/onboarding):
-- what they skipped ({step: skipped_at}), when they dismissed it, when it
-- was completed. Whether a step is done is read live, never stored. No row
-- is a fresh checklist: members who join start with it active.
CREATE TABLE IF NOT EXISTS users_onboarding
(
    "user"       UUID        NOT NULL,
    workspace    UUID        NOT NULL,
    skipped      JSONB       NOT NULL DEFAULT '{}'::JSONB,
    dismissed_at TIMESTAMPTZ NULL,
    completed_at TIMESTAMPTZ NULL
);

ALTER TABLE users_onboarding ADD CONSTRAINT users_onboarding_pk PRIMARY KEY ("user", workspace);

ALTER TABLE users_onboarding
    ADD CONSTRAINT users_onboarding_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE users_onboarding
    ADD CONSTRAINT users_onboarding_workspace_fk
        FOREIGN KEY (workspace) REFERENCES workspaces(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE users_onboarding
    ADD CONSTRAINT users_onboarding_skipped_check CHECK (jsonb_typeof(skipped) = 'object');

-- The members from before the checklist go straight to Today: completed
-- when they joined.
INSERT INTO users_onboarding ("user", workspace, completed_at)
SELECT "user", workspace, added_on FROM users_workspaces
ON CONFLICT DO NOTHING;
-- +goose StatementEnd

-- +goose StatementBegin
-- Whether a member wrote in a workspace's chats (the checklist's "hello"
-- step), without reading whole channels.
CREATE INDEX IF NOT EXISTS chats_messages_author_index ON chats_messages (workspace, author)
    WHERE kind <> 'system' AND deleted_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS chats_messages_author_index;
DROP TABLE IF EXISTS users_onboarding;
-- +goose StatementEnd
