# e2ee (REST resource)

Serves the end-to-end encryption identities of private chats ([e2ee](../../../e2ee/README.md)) to any authenticated user; identities are instance-wide, not per workspace. Binary values (keys, credentials, key packages, payloads) are base64 in JSON.

## Endpoints

| Method | Path                               | Auth                                                    | Status | Description                                                                                                           |
|--------|------------------------------------|---------------------------------------------------------|--------|-----------------------------------------------------------------------------------------------------------------------|
| GET    | `/e2ee/backup`                     | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | My backup key, wrapped twice, and the backup's size                                                                   |
| GET    | `/e2ee/backup/policy`              | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | What my master password must meet (`min_entropy_bits`, `allow_common`), to check on the device                        |
| PUT    | `/e2ee/backup`                     | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Set my backup key (a new one empties the backup)                                                                      |
| PATCH  | `/e2ee/backup`                     | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Rewrap it with a new master password (`version`)                                                                      |
| DELETE | `/e2ee/backup`                     | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Delete my backup                                                                                                      |
| POST   | `/e2ee/backup/chunks`              | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `201`  | Add a chunk (`device`, `version`, `workspace`, `chunk`)                                                               |
| GET    | `/e2ee/backup/chunks`              | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | My chunks (`after`, `limit`), and the withheld workspaces                                                             |
| POST   | `/e2ee/backup/restored`            | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Announce that a device (`device`) restored my account                                                                 |
| GET    | `/e2ee/identity`                   | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | My signing key and active devices (`404` before I set one)                                                            |
| PUT    | `/e2ee/identity`                   | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Set my signing key (a different one is a new identity)                                                                |
| GET    | `/e2ee/users/identities?user_id=...` | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Up to 100 users' signing keys and devices in one call; users without an identity or sharing no workspace are left out |
| GET    | `/e2ee/users/{user_id}/identity`   | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Someone's signing key and devices (a shared workspace)                                                                |
| POST   | `/e2ee/devices`                    | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `201`  | Register a device: credential signed by my signing key                                                                |
| DELETE | `/e2ee/devices/{id}`               | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Revoke a device                                                                                                       |
| POST   | `/e2ee/devices/{id}/key-packages`  | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Add key packages (`key_packages`, `last_resort`)                                                                      |
| GET    | `/e2ee/devices/{id}/key-packages`  | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | How many one-time key packages are left                                                                               |
| POST   | `/e2ee/key-packages/claim`         | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Take a key package per device of `users`                                                                              |
| POST   | `/e2ee/links`                      | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `201`  | Open a device link (`public_key`)                                                                                     |
| GET    | `/e2ee/links/{id}`                 | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Read a link, from an existing device                                                                                  |
| PUT    | `/e2ee/links/{id}`                 | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Answer it with the encrypted signing key (`payload`)                                                                  |
| POST   | `/e2ee/links/{id}/consume`         | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Take the payload, once, from the new device                                                                           |
| GET    | `/e2ee/verifications`              | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Peers I verified, and whether their identity changed                                                                  |
| PUT    | `/e2ee/verifications/{user_id}`    | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Mark a peer verified at an identity `version`                                                                         |
| DELETE | `/e2ee/verifications/{user_id}`    | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Remove the mark                                                                                                       |

## Errors

| Domain error                                                                        | REST error               |
|-------------------------------------------------------------------------------------|--------------------------|
| `ErrNoIdentity`, `ErrNoSuchUser`, `ErrNoSuchDevice`, `ErrNoSuchLink`, `ErrNoBackup` | `404`                    |
| `ErrTooManyDevices`, `ErrStaleIdentity`, `ErrBackupFull`                            | `409`                    |
| `ErrBackupChanged`                                                                  | `409` with a field error |
| `ErrInvalidKey`, `ErrInvalidSignature`, `ErrInvalidChunk`, `ErrNotWorkspaceMember`  | `422` with a field error |
| `ErrInvalidDevice`, `ErrInvalidKeyPackages`, `ErrInvalidLink`, `ErrInvalidBackup`   | `422`                    |

## Dependencies

| Dependency                        | Description           |
|-----------------------------------|-----------------------|
| [`E2EE`](../../../e2ee/README.md) | Encryption identities |
