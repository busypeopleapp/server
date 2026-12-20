# e2ee

The Go client of BusyPeople's end-to-end encryption: what a device does to take part in private chats, byte for byte as the web, desktop and mobile apps do it, so that each reads what the others write. It is a Go module of its own, `busypeople.tech/server/pkg/e2ee`, versioned with the server: each release `vX.Y.Z` of the server is also tagged `pkg/e2ee/vX.Y.Z`. Importing it pulls none of the server's dependencies: the standard library, `golang.org/x/crypto` (argon2id), `github.com/google/uuid` and [`github.com/thomas-vilte/mls-go`](https://github.com/thomas-vilte/mls-go) for MLS.

```sh
go get busypeople.tech/server/pkg/e2ee@v1.2.3
```

The server never uses it: it only relays and stores what this package makes ([`internal/pkg/e2ee`](../../internal/pkg/e2ee/README.md)), and never sees a private key nor a message's content.

| Part                                      | Does                                                                           |
|-------------------------------------------|--------------------------------------------------------------------------------|
| [Devices](#devices-and-credentials)       | A device's MLS credential, signed by its user's signing key                    |
| [Key packages](#key-packages)             | The one-time MLS key packages a device uploads                                 |
| [Groups](#groups)                         | A chat's MLS group: create, join, commit, apply, members, read key, state      |
| [Messages and files](#messages-and-files) | A message sealed with the epoch's read key and signed; a file with its own key |
| [Backup](#backup)                         | Backup chunks, the master password's key, the recovery text                    |
| [Device links](#device-links)             | The code a new device shows, its fingerprint, the payload sealed to it         |
| [Safety codes](#safety-codes)             | The code two users compare                                                     |
| [Test vectors](#test-vectors)             | Shared with the web: `web.json` checked here, `go.json` made here              |

## Devices and credentials

A user has one Ed25519 signing key per instance; each of their devices has its own Ed25519 MLS signature key (`Device`). A device's credential (`DeviceCredential`) is `BP-MLS-1` (ASCII, 8 bytes), the user id (16 bytes) and the device key (32 bytes); the user's signing key signs it (`SignCredential`), and peers trust only the devices their user signed (`VerifyCredential`, which also refuses a device of another user than the one expected).

## Key packages

`NewKeyPackage` makes a key package whose leaf carries the device credential, signed by the device key, with no expiry (like the web's: from 0 to 2⁶³−1). `Encoded` is the MLS message as uploaded, `Private` the init, HPKE and signature private keys the device keeps to join from a welcome. `ReadKeyPackage` checks someone's key package and returns its user and device key: its credential must name the key that signs it.

## Groups

Each private chat is an MLS group (RFC 9420, suite `MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519`) whose id is the chat id's 16 bytes.

| Method                              | Does                                                                                                                                             |
|-------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------|
| `CreateGroup(chat, device)`         | A group with the device alone in it                                                                                                              |
| `JoinGroup(welcome, packages)`      | Joins from a welcome (ratchet tree in its extension) with whichever key package it was made for, newest first; returns the index of the one used |
| `Group.Commit(device, add, remove)` | Removes the leaves given and adds the key packages given in one commit (a public message), plus a welcome for the devices added                  |
| `Group.Apply(commit)`               | Applies another device's commit, private or public                                                                                               |
| `Group.Members()`                   | The devices in leaf order: leaf, user, device key                                                                                                |
| `Group.ReadKey()`                   | The epoch's read key: the MLS exporter, label `busypeople chat read key`, context the group id, 32 bytes                                         |
| `Group.Marshal`, `UnmarshalGroup`   | The group's state, to keep (encrypted) between sessions                                                                                          |

A member whose leaf is not a device (its credential not a device credential, or naming another key than the leaf's) fails a join or a commit (`ErrForeignLeaf`). A `Commit` or `Apply` that fails leaves the group as it was.

## Messages and files

`SealMessage` seals a message's content (its JSON) for a `MessageRef`: the chat, the message and the epoch, which it is bound to (the epoch's generation is not). The result is version `0x01`, a nonce (12 bytes), then AES-256-GCM with the read key of the device key (32 bytes), its Ed25519 signature (64 bytes) of the associated data followed by the content, and the content; the associated data is `BP-MSG-1`, the chat id, the message id and the epoch (8 bytes, big-endian). `OpenMessage` opens it and checks the signature; the caller checks the device is a member of the epoch.

`SealFile` and `OpenFile` encrypt a file with its own key (`NewKey`), carried in the message: a nonce, then the ciphertext and its tag.

## Backup

`SealChunk` and `OpenChunk` seal a chunk of the key backup with the backup key, and the backup key itself with the recovery key or the master password's key (same layout as a file). A chunk's JSON is a list of `IdentityEntry` and `EpochsEntry`, bytes written as `{"$b": "<standard base64>"}` (`Bytes`).

`PasswordKey` is argon2id (version 0x13) of the password with its `PasswordParams`, which the server stores as the JSON `{"m", "p", "salt", "t"}` (`Encode`, `ParsePasswordParams`). `RecoveryText` writes the recovery key in Crockford's base32 by groups of 4 joined by `-`; `ParseRecoveryText` reads it whatever its case, spaces and dashes.

## Device links

A new device shows a code (`LinkCode`: base64url of the link id and its X25519 key) and a fingerprint (`Fingerprint`: 12 digits from SHA-256 of the key). The existing device seals the user's signing secret key to it (`SealLink`: version `0x01`, an ephemeral X25519 key, then AES-256-GCM with the HKDF-SHA256 of the shared secret, info `busypeople e2ee device link v1`); the new device opens it (`OpenLink`).

## Safety codes

`SafetyCode` is the 60-digit code two users compare, the user with the lower id first; it matches the server's reference in [`internal/pkg/e2ee`](../../internal/pkg/e2ee/README.md#verifications-and-safety-codes).

## Test vectors

The vectors in `testdata` are shared with the web (`packages/lib/src/e2ee/vectors`, whose README is the format's reference), so that each client proves it reads what the other writes:

| File       | Made by                                            | Checked by                    |
|------------|----------------------------------------------------|-------------------------------|
| `web.json` | the web's code, copied here by hand                | `TestWebVectors`, and the web |
| `go.json`  | `TestGoVectors -update-vectors`, copied to the web | `TestGoVectors`, and the web  |

```sh
cd pkg/e2ee && go test -run TestGoVectors -args -update-vectors
```

Every run makes new random keys: regenerate `go.json` only when the code or the format changes, and copy it to the web's `packages/lib/src/e2ee/vectors/go.json`. Copy `web.json` again when the web regenerates it.
