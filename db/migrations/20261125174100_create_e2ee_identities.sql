-- +goose Up
-- +goose StatementBegin

-- End-to-end encryption identities of private chats (see
-- internal/pkg/e2ee/README.md). One identity per user for the whole instance, so these
-- tables are keyed by user rather than workspace. The server stores public
-- keys and opaque MLS data; it never sees private keys nor message content.

-- A user's signing key, which signs their devices. A new key is a new
-- identity: `version` increments, the devices go, verifications lapse.
CREATE TABLE IF NOT EXISTS e2ee_identities
(
    "user"      UUID        NOT NULL,
    signing_key BYTEA       NOT NULL,
    version     INTEGER     NOT NULL DEFAULT 1,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    changed_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE e2ee_identities ADD CONSTRAINT e2ee_identities_pk PRIMARY KEY ("user");

ALTER TABLE e2ee_identities
    ADD CONSTRAINT e2ee_identities_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE e2ee_identities
    ADD CONSTRAINT e2ee_identities_signing_key_check CHECK (octet_length(signing_key) = 32);

-- Devices: each has its own MLS identity (`credential`), signed by the
-- user's signing key (`signature`, Ed25519) at `identity_version`.
CREATE TABLE IF NOT EXISTS e2ee_devices
(
    id               UUID        NOT NULL DEFAULT uuidv7(),
    "user"           UUID        NOT NULL,
    name             TEXT        NOT NULL,
    credential       BYTEA       NOT NULL,
    signature        BYTEA       NOT NULL,
    identity_version INTEGER     NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at       TIMESTAMPTZ NULL
);

ALTER TABLE e2ee_devices ADD CONSTRAINT e2ee_devices_pk PRIMARY KEY (id);

ALTER TABLE e2ee_devices
    ADD CONSTRAINT e2ee_devices_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS e2ee_devices_user_index ON e2ee_devices("user") WHERE revoked_at IS NULL;

-- MLS KeyPackages devices publish so others can add them to groups. Each
-- is used once, but for one last-resort package per device, kept.
CREATE TABLE IF NOT EXISTS e2ee_key_packages
(
    id          UUID        NOT NULL DEFAULT uuidv7(),
    device      UUID        NOT NULL,
    key_package BYTEA       NOT NULL,
    last_resort BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE e2ee_key_packages ADD CONSTRAINT e2ee_key_packages_pk PRIMARY KEY (id);

ALTER TABLE e2ee_key_packages
    ADD CONSTRAINT e2ee_key_packages_device_fk
        FOREIGN KEY (device) REFERENCES e2ee_devices(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS e2ee_key_packages_device_index ON e2ee_key_packages(device, last_resort, id);

CREATE UNIQUE INDEX IF NOT EXISTS e2ee_key_packages_last_resort_unique
    ON e2ee_key_packages(device) WHERE last_resort;

-- One-time relay linking a new device: it posts an ephemeral public key,
-- an existing device of the same user posts the signing key encrypted to
-- it, and the new device takes it once. Short-lived.
CREATE TABLE IF NOT EXISTS e2ee_device_links
(
    id         UUID        NOT NULL DEFAULT uuidv7(),
    "user"     UUID        NOT NULL,
    public_key BYTEA       NOT NULL,
    payload    BYTEA       NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL
);

ALTER TABLE e2ee_device_links ADD CONSTRAINT e2ee_device_links_pk PRIMARY KEY (id);

ALTER TABLE e2ee_device_links
    ADD CONSTRAINT e2ee_device_links_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- Safety code verifications: a user verified a peer's identity at a version;
-- a new peer identity makes the mark stale.
CREATE TABLE IF NOT EXISTS e2ee_verifications
(
    "user"           UUID        NOT NULL,
    peer             UUID        NOT NULL,
    identity_version INTEGER     NOT NULL,
    verified_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE e2ee_verifications ADD CONSTRAINT e2ee_verifications_pk PRIMARY KEY ("user", peer);

ALTER TABLE e2ee_verifications
    ADD CONSTRAINT e2ee_verifications_user_fk
        FOREIGN KEY ("user") REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

ALTER TABLE e2ee_verifications
    ADD CONSTRAINT e2ee_verifications_peer_fk
        FOREIGN KEY (peer) REFERENCES users(id)
            ON UPDATE CASCADE ON DELETE CASCADE;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS e2ee_verifications;
DROP TABLE IF EXISTS e2ee_device_links;
DROP TABLE IF EXISTS e2ee_key_packages;
DROP TABLE IF EXISTS e2ee_devices;
DROP TABLE IF EXISTS e2ee_identities;
-- +goose StatementEnd
