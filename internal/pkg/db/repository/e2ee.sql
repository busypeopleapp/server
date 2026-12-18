--
-- End-to-end encryption identities, devices, key packages, device links
-- and verifications. See internal/pkg/e2ee/README.md
--

-- name: SelectE2EEIdentity :one
SELECT * FROM e2ee_identities WHERE "user" = sqlc.arg(user_id)::UUID;

-- name: SelectSharedE2EEIdentities :many
--
-- The identities among `users` the actor may see: their own, and those of
-- users active in a workspace they are active in. By user.
--
SELECT i.* FROM e2ee_identities i
WHERE i."user" = ANY(sqlc.arg(users)::UUID[])
  AND (
      i."user" = sqlc.arg(actor)::UUID
      OR EXISTS (
          SELECT 1 FROM users_workspaces a
          JOIN users_workspaces b ON b.workspace = a.workspace
          WHERE a."user" = sqlc.arg(actor)::UUID AND a.active
            AND b."user" = i."user" AND b.active
      )
  )
ORDER BY i."user";

-- name: InsertE2EEIdentity :one
--
-- Sets a user's first signing key; no row when they have one.
--
INSERT INTO e2ee_identities ("user", signing_key)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(signing_key)::BYTEA)
ON CONFLICT ("user") DO NOTHING
RETURNING *;

-- name: ReplaceE2EEIdentity :one
--
-- A new signing key: a new identity, at the next version.
--
UPDATE e2ee_identities SET
    signing_key = sqlc.arg(signing_key)::BYTEA,
    version     = version + 1,
    changed_at  = NOW()
WHERE "user" = sqlc.arg(user_id)::UUID
RETURNING *;

-- name: RevokeUserE2EEDevices :exec
--
-- Revokes every device of a user, and drops their key packages.
--
WITH revoked AS (
    UPDATE e2ee_devices SET revoked_at = NOW()
    WHERE "user" = sqlc.arg(user_id)::UUID AND revoked_at IS NULL
    RETURNING id
)
DELETE FROM e2ee_key_packages WHERE device IN (SELECT id FROM revoked);

-- name: SharesE2EEWorkspace :one
--
-- Whether two users are active members of a same workspace: who may see
-- someone's identity, claim their key packages or verify them.
--
SELECT EXISTS (
    SELECT 1 FROM users_workspaces a
    JOIN users_workspaces b ON b.workspace = a.workspace
    WHERE a."user" = sqlc.arg(user_id)::UUID AND a.active
      AND b."user" = sqlc.arg(peer)::UUID AND b.active
);

-- Devices --------------------------------------------------------------------

-- name: InsertE2EEDevice :one
INSERT INTO e2ee_devices ("user", name, credential, signature, identity_version)
VALUES (
    sqlc.arg(user_id)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(credential)::BYTEA,
    sqlc.arg(signature)::BYTEA,
    sqlc.arg(identity_version)::INTEGER
)
RETURNING *;

-- name: CountUserE2EEDevices :one
SELECT COUNT(1) FROM e2ee_devices WHERE "user" = sqlc.arg(user_id)::UUID AND revoked_at IS NULL;

-- name: SelectUserE2EEDevices :many
SELECT * FROM e2ee_devices
WHERE "user" = sqlc.arg(user_id)::UUID AND revoked_at IS NULL
ORDER BY created_at, id;

-- name: SelectUsersE2EEDevices :many
SELECT * FROM e2ee_devices
WHERE "user" = ANY(sqlc.arg(users)::UUID[]) AND revoked_at IS NULL
ORDER BY "user", created_at, id;

-- name: SelectE2EEDevice :one
SELECT * FROM e2ee_devices WHERE id = sqlc.arg(id)::UUID;

-- name: RevokeE2EEDevice :execrows
--
-- Revokes a device of a user, and drops its key packages.
--
WITH revoked AS (
    UPDATE e2ee_devices SET revoked_at = NOW()
    WHERE id = sqlc.arg(id)::UUID AND "user" = sqlc.arg(user_id)::UUID AND revoked_at IS NULL
    RETURNING id
), dropped AS (
    DELETE FROM e2ee_key_packages WHERE device IN (SELECT id FROM revoked)
)
SELECT id FROM revoked;

-- Key packages ---------------------------------------------------------------

-- name: InsertE2EEKeyPackages :exec
INSERT INTO e2ee_key_packages (device, key_package)
SELECT sqlc.arg(device)::UUID, p FROM UNNEST(sqlc.arg(key_packages)::BYTEA[]) AS p;

-- name: ReplaceE2EELastResortKeyPackage :exec
--
-- Sets a device's last-resort key package, used when it has no other.
--
INSERT INTO e2ee_key_packages (device, key_package, last_resort)
VALUES (sqlc.arg(device)::UUID, sqlc.arg(key_package)::BYTEA, TRUE)
ON CONFLICT (device) WHERE last_resort DO UPDATE SET key_package = EXCLUDED.key_package, created_at = NOW();

-- name: CountE2EEKeyPackages :one
--
-- A device's one-time key packages left, its last-resort one aside.
--
SELECT COUNT(1) FROM e2ee_key_packages WHERE device = sqlc.arg(device)::UUID AND NOT last_resort;

-- name: ClaimE2EEKeyPackage :one
--
-- Takes a key package of a device to add it to a group: a one-time one,
-- removed, or its last-resort one when none is left. No row without any.
--
WITH one AS (
    SELECT id FROM e2ee_key_packages
    WHERE device = sqlc.arg(device)::UUID AND NOT last_resort
    ORDER BY id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
), taken AS (
    DELETE FROM e2ee_key_packages k USING one WHERE k.id = one.id
    RETURNING k.key_package, k.last_resort
)
SELECT key_package, last_resort FROM taken
UNION ALL
SELECT key_package, last_resort FROM e2ee_key_packages
WHERE device = sqlc.arg(device)::UUID AND last_resort AND NOT EXISTS (SELECT 1 FROM taken)
LIMIT 1;

-- Device links ---------------------------------------------------------------

-- name: InsertE2EEDeviceLink :one
INSERT INTO e2ee_device_links ("user", public_key, expires_at)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(public_key)::BYTEA, sqlc.arg(expires_at)::TIMESTAMPTZ)
RETURNING *;

-- name: SelectE2EEDeviceLink :one
SELECT * FROM e2ee_device_links
WHERE id = sqlc.arg(id)::UUID AND "user" = sqlc.arg(user_id)::UUID AND expires_at > NOW();

-- name: SetE2EEDeviceLinkPayload :execrows
UPDATE e2ee_device_links SET payload = sqlc.arg(payload)::BYTEA
WHERE id = sqlc.arg(id)::UUID AND "user" = sqlc.arg(user_id)::UUID AND payload IS NULL AND expires_at > NOW();

-- name: ConsumeE2EEDeviceLink :one
--
-- Takes the payload of a link, once: the link goes.
--
DELETE FROM e2ee_device_links
WHERE id = sqlc.arg(id)::UUID AND "user" = sqlc.arg(user_id)::UUID AND payload IS NOT NULL AND expires_at > NOW()
RETURNING payload;

-- name: DeleteExpiredE2EEDeviceLinks :exec
DELETE FROM e2ee_device_links WHERE expires_at <= NOW();

-- Verifications --------------------------------------------------------------

-- name: UpsertE2EEVerification :exec
INSERT INTO e2ee_verifications ("user", peer, identity_version)
VALUES (sqlc.arg(user_id)::UUID, sqlc.arg(peer)::UUID, sqlc.arg(identity_version)::INTEGER)
ON CONFLICT ("user", peer) DO UPDATE SET identity_version = EXCLUDED.identity_version, verified_at = NOW();

-- name: DeleteE2EEVerification :execrows
DELETE FROM e2ee_verifications WHERE "user" = sqlc.arg(user_id)::UUID AND peer = sqlc.arg(peer)::UUID;

-- name: SelectE2EEVerifications :many
--
-- A user's verifications, each with whether the peer's identity changed
-- since (the mark then lapsed).
--
SELECT v.peer, v.identity_version, v.verified_at, (i.version IS DISTINCT FROM v.identity_version)::BOOLEAN AS changed
FROM e2ee_verifications v
LEFT JOIN e2ee_identities i ON i."user" = v.peer
WHERE v."user" = sqlc.arg(user_id)::UUID
ORDER BY v.verified_at DESC;
