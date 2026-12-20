// Package e2ee is the Go client of BusyPeople's end-to-end encryption: what
// a device does to take part in private chats, byte for byte as the web,
// desktop and mobile apps do it, so that each reads what the others write.
//
// The server only relays and stores what this package makes: it never sees
// a private key nor a message's content.
//
//   - [DeviceCredential] and [SignCredential]: a device's MLS credential,
//     signed by its user's signing key.
//   - [NewKeyPackage]: the one-time MLS key packages a device uploads.
//   - [Group]: a chat's MLS group (RFC 9420, suite
//     MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519): create, join from a
//     welcome, commit added and removed devices, apply others' commits,
//     its members and its epoch's read key, and its state to keep.
//   - [SealMessage] and [OpenMessage]: a message, sealed with the epoch's
//     read key and signed by the sending device.
//   - [SealFile] and [OpenFile]: a file, with a key of its own.
//   - [SealChunk], [PasswordKey], [RecoveryText]: the key backup.
//   - [LinkCode], [Fingerprint], [SealLink]: linking a new device.
//   - [SafetyCode]: the code two users compare.
//
// The test vectors in testdata are shared with the web: web.json is made by
// the web's code and checked here, go.json is made here and checked there.
package e2ee
