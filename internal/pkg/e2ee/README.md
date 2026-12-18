# e2ee

End-to-end encryption identities of private chats: users' signing keys, their devices and MLS key packages, device linking, safety code verifications and key backups. The server stores public keys and opaque MLS data only; it never sees a private key nor message content.

One identity per user for the whole instance, whatever their workspaces: these tables are keyed by user, an exception to the "workspace in every key" rule of chats. Someone's identity, devices and key packages are visible to the users sharing an active workspace with them (`ErrNoSuchUser` otherwise).

## Identities

| Method        | Effect                                                                                                                                                                                                                                              |
|---------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `SetIdentity` | Sets the actor's Ed25519 signing key. The first creates their identity; the same key changes nothing; a different key is a **new identity**: `version` increments, every device is revoked with its key packages, and contacts' verifications lapse |
| `Identity`    | A user's signing key, version and active devices                                                                                                                                                                                                    |
| `Identities`  | The same for several users in two queries, by user; users without an identity, or sharing no active workspace with the actor, are left out                                                                                                          |

## Devices and key packages

| Method             | Effect                                                                                                                                                                                                                                                                             |
|--------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `AddDevice`        | Registers a device: its MLS credential, signed (Ed25519) by the user's current signing key. Clients refuse unsigned devices, so the server cannot slip one in; it also checks the signature, refusing garbage early (`ErrInvalidSignature`). Up to [`MaxDevices`](devices.go) (20) |
| `RevokeDevice`     | Revokes a device: it gets no more keys, its key packages go                                                                                                                                                                                                                        |
| `AddKeyPackages`   | Adds up to 100 one-time MLS KeyPackages (a device keeps at most 200) and replaces its last-resort one                                                                                                                                                                              |
| `KeyPackagesCount` | How many one-time key packages a device has left, for it to top them up                                                                                                                                                                                                            |
| `ClaimKeyPackages` | Takes a key package of every active device of the given users, to add them to a group: a one-time one (removed; concurrent claims skip each other's rows), or the last-resort one (kept) when none is left. Devices without any are left out                                       |

## Device links

A new device gets the signing key from an existing one through a one-time relay of ciphertext:

1. `OpenLink`: the new device posts an ephemeral X25519 public key, and shows the link and the key as a QR or a short code. The link lives [`LinkTTL`](links.go) (10 minutes).
2. `Link`: an existing device of the same user reads the link, checking the key against what the new device shows.
3. `AnswerLink`: it posts the signing key, encrypted to that public key, once.
4. `ConsumeLink`: the new device takes the payload; the link is gone.

## Verifications and safety codes

`Verify` marks a peer verified at their current identity version (`ErrStaleIdentity` otherwise), after the two users compared their [`SafetyCode`](safety.go); `Verifications` lists them with whether the peer's identity changed since (the mark lapsed). `Unverify` removes a mark.

`SafetyCode` is the reference implementation clients must match (a test pins a vector): 30 digits per party, the party with the lower user id first. A party's digits: `hash = SHA-512(0x0000 || signing key || user id bytes)`, then 5199 times `hash = SHA-512(hash || signing key)`; each of the first six 5-byte chunks of the hash, read as a big-endian integer modulo 100000, gives 5 digits.

## Key backups

A random backup key, which only clients see, encrypts an append-only list of chunks: the per-epoch read keys devices processed, attachment keys and the encrypted signing key. The server keeps the backup key wrapped twice (by the recovery key and by the master password, derived on devices with `argon2id`) and the chunks, seeing only their size. One backup per user, like their identity.

| Method                   | Effect                                                                                                                                                                                                                                                                                              |
|--------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `SetBackup`              | Sets the backup key, wrapped twice (up to [`MaxWrapSize`](backups.go), 1 KiB, each). Needs an identity. A new backup key replaces the previous one at the next `version` and drops its chunks: devices upload theirs again                                                                          |
| `RewrapBackup`           | Changes the master password: rewraps the backup key of a `version` only (`ErrBackupChanged` for another)                                                                                                                                                                                            |
| `Backup`, `DeleteBackup` | Reads the wrapped key and the size; deletes the backup and its chunks                                                                                                                                                                                                                               |
| `AddBackupChunk`         | Appends a chunk (up to [`MaxChunkSize`](backups.go), 64 KiB) encrypted with the key of a `version`, from one of the user's devices, up to [`MaxBackupSize`](backups.go) (256 MiB) in all (`ErrBackupFull`). A chunk about a workspace's private chats carries it; the user must be an active member |
| `BackupChunks`           | Lists the chunks, oldest first. Chunks of workspaces the user left are withheld, and so are those of workspaces that turned `chats.private.recovery_enabled` off, listed in `Withheld` so clients can say why                                                                                       |
| `Restored`               | A device of the user restored the account from the backup: announces it, for private chats to post a notice                                                                                                                                                                                         |

Withholding applies to every read of the backup while the switch is off, not only to restores: the server cannot tell a restore from a new device, and a restored user registering a device would otherwise read them again. Turning the switch back on releases them. The recovery switch is read through the `WorkspacePolicy` dependency, which the chats handler implements.

`BackupPolicy` tells devices what the master password must meet, for them to check it before wrapping the backup key (the server never sees that password): the strictest `chats.private.master_password_min_entropy_bits` of the user's active workspaces (75 without any), computed like login passwords (`auth.PasswordEntropyBits`), and never a common password.

## Events

A new identity, a device added or revoked, a restore, and a key backup set up (`SetBackup`) or removed (`DeleteBackup`) publish [`E2EEIdentityUpdated`](../broker/messages/e2ee_identity_updated.go) on `ChannelNormal`, in the transaction of the change, for private chats to follow and for [realtime](../realtime/README.md) to tell the user's own sockets (`e2ee.updated`). Backup changes leave private chats untouched.

## Errors

| Error                   | Condition                                                                                             |
|-------------------------|-------------------------------------------------------------------------------------------------------|
| `ErrNoIdentity`         | The user has no signing key yet                                                                       |
| `ErrNoSuchUser`         | A user the actor shares no workspace with                                                             |
| `ErrInvalidKey`         | A signing key that is not an Ed25519 public key                                                       |
| `ErrNoSuchDevice`       | A device that is not the actor's, or revoked                                                          |
| `ErrInvalidSignature`   | A device credential not signed by the user's signing key                                              |
| `ErrInvalidDevice`      | A missing or too long name, or a credential over 4096 bytes                                           |
| `ErrTooManyDevices`     | A 21st active device                                                                                  |
| `ErrInvalidKeyPackages` | No key package, more than 100 at once or 200 kept, one over 16 KiB, or a claim of more than 100 users |
| `ErrNoSuchLink`         | A link that is not the actor's, expired, answered or consumed                                         |
| `ErrInvalidLink`        | A link key that is not X25519, or a payload over 16 KiB                                               |
| `ErrStaleIdentity`      | Verifying a peer at a version that is not their current identity                                      |
| `ErrNoBackup`           | The user has no key backup                                                                            |
| `ErrInvalidBackup`      | A missing or too large wrapped key or password parameters, or a method other than `argon2id`          |
| `ErrBackupChanged`      | A chunk or a rewrap for a backup key that was replaced                                                |
| `ErrInvalidChunk`       | An empty chunk, or one over 64 KiB                                                                    |
| `ErrBackupFull`         | A chunk that would take the backup over 256 MiB                                                       |
| `ErrNotWorkspaceMember` | A chunk of a workspace the user is not an active member of                                            |

## Dependencies

| Dependency                                      | Description                                                                              |
|-------------------------------------------------|------------------------------------------------------------------------------------------|
| [`Broker`](../broker/README.md)                 | Identity change announcements                                                            |
| `WorkspacePolicy` ([chats](../chats/README.md)) | Whether a workspace allows restoring its private chats, and its master password strength |
| [`db.Handler`](../db/README.md)                 | Database access                                                                          |

## fx integration

```go
fx.New(
    e2ee.Module,
    // ...
)
```

## Metrics

Declared in [metrics.go](metrics.go) (`bp_e2ee_<category>_...`). The commits of the MLS groups are stored and counted by the [chats](../chats/README.md) (`bp_chats_mls_commits_total`).

| Metric                             | Type    | Labels   | Description                                                                        |
|------------------------------------|---------|----------|------------------------------------------------------------------------------------|
| `keys_key_packages_uploaded_total` | counter |          | Key packages uploaded by devices                                                   |
| `keys_key_packages_claimed_total`  | counter |          | Key packages claimed, to add devices to groups                                     |
| `keys_device_links_total`          | counter | `result` | Device links consumed: `linked`, or `not_found` (unknown, expired or already used) |
| `keys_backups_total`               | counter | `op`     | Key backups: `stored` (set) or `restored` (an account restored from it)            |
