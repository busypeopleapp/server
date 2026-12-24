-- +goose Up
-- The SFUs are call nodes now (calls_nodes), with their own address and the
-- keys of calls_keys: the address and the secret of the only one are gone.
DELETE FROM settings WHERE "key" IN ('chats.calls.sfu_url', 'chats.calls.sfu_secret');

-- +goose Down
-- The previous version generates a secret when it starts; the address must be
-- set again.
SELECT 1;
