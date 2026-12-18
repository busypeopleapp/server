package e2ee

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/pkg/types"
)

// UserInput is a request of the caller about their own identity.
type UserInput struct {
	auth.AuthenticatedUser
}

// PutIdentityInput sets the caller's signing key.
type PutIdentityInput struct {
	auth.AuthenticatedUser

	SigningKey []byte `description:"Ed25519 public key (base64). A different key than the current one is a new identity: every device is revoked." json:"signing_key" validate:"required,len=32"`
}

// PeerInput designates another user.
type PeerInput struct {
	auth.AuthenticatedUser

	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// GetIdentitiesInput reads the identities of several users.
type GetIdentitiesInput struct {
	auth.AuthenticatedUser

	UserIDs []types.IDV7 `query:"user_id" description:"Users to read (repeat the param)" validate:"min=1,max=100"`
}

// PostDeviceInput registers a device.
type PostDeviceInput struct {
	auth.AuthenticatedUser

	Name       string `description:"Device name, up to 100 characters"                                        json:"name"       validate:"required,max=400"`
	Credential []byte `description:"The device's MLS credential (base64)"                                     json:"credential" validate:"required,max=4096"`
	Signature  []byte `description:"Ed25519 signature of the credential by the caller's signing key (base64)" json:"signature"  validate:"required,len=64"`
}

// DeviceInput designates a device of the caller.
type DeviceInput struct {
	auth.AuthenticatedUser

	ID types.IDV7 `path:"id" description:"Identifier of the device"`
}

// PostKeyPackagesInput adds key packages to a device of the caller.
type PostKeyPackagesInput struct {
	auth.AuthenticatedUser

	ID          types.IDV7 `path:"id" description:"Identifier of the device"`
	KeyPackages [][]byte   `          description:"One-time MLS KeyPackages (base64), up to 100"                json:"key_packages,omitempty" validate:"max=100"`
	LastResort  []byte     `          description:"Last-resort KeyPackage (base64), used when no other is left" json:"last_resort,omitempty"`
}

// PostClaimInput claims key packages of users' devices.
type PostClaimInput struct {
	auth.AuthenticatedUser

	Users []types.IDV7 `description:"Users whose devices to add to a group, up to 100" json:"users" validate:"required,min=1,max=100"`
}

// PostLinkInput opens a device link.
type PostLinkInput struct {
	auth.AuthenticatedUser

	PublicKey []byte `description:"Ephemeral X25519 public key of the new device (base64)" json:"public_key" validate:"required,len=32"`
}

// LinkInput designates a device link of the caller.
type LinkInput struct {
	auth.AuthenticatedUser

	ID types.IDV7 `path:"id" description:"Identifier of the link"`
}

// PutLinkInput answers a device link.
type PutLinkInput struct {
	auth.AuthenticatedUser

	ID      types.IDV7 `path:"id" description:"Identifier of the link"`
	Payload []byte     `          description:"The signing key, encrypted to the link's public key (base64)" json:"payload" validate:"required,max=16384"`
}

// PutVerificationInput marks a peer verified.
type PutVerificationInput struct {
	auth.AuthenticatedUser

	UserID  types.IDV7 `path:"user_id" description:"Identifier of the peer"`
	Version int32      `               description:"The peer's identity version the safety codes were compared at" json:"version" validate:"required,min=1"`
}

// PutBackupInput sets the caller's backup key, wrapped twice.
type PutBackupInput struct {
	auth.AuthenticatedUser

	RecoveryWrap   []byte `description:"Backup key wrapped by the recovery key (base64)"                                               json:"recovery_wrap"   validate:"required,max=1024"`
	PasswordWrap   []byte `description:"Backup key wrapped by the master password (base64)"                                            json:"password_wrap"   validate:"required,max=1024"`
	PasswordMethod string `description:"How devices derive the master password: argon2id"                                              json:"password_method" validate:"required,oneof=argon2id"`
	PasswordParams []byte `description:"Parameters of the derivation, such as its salt and costs (base64), as the client encodes them" json:"password_params" validate:"required,max=1024"`
}

// PatchBackupInput rewraps the caller's backup key with a new master
// password.
type PatchBackupInput struct {
	auth.AuthenticatedUser

	Version        int32  `description:"Version of the backup key being rewrapped"                                                     json:"version"         validate:"min=1"`
	PasswordWrap   []byte `description:"Backup key wrapped by the new master password (base64)"                                        json:"password_wrap"   validate:"required,max=1024"`
	PasswordMethod string `description:"How devices derive the master password: argon2id"                                              json:"password_method" validate:"required,oneof=argon2id"`
	PasswordParams []byte `description:"Parameters of the derivation, such as its salt and costs (base64), as the client encodes them" json:"password_params" validate:"required,max=1024"`
}

// PostBackupChunkInput appends a chunk to the caller's backup.
type PostBackupChunkInput struct {
	auth.AuthenticatedUser

	Device    types.IDV7  `description:"The caller's device that uploads it"                      json:"device"              validate:"required"`
	Version   int32       `description:"Version of the backup key that encrypted it"              json:"version"             validate:"min=1"`
	Workspace *types.IDV7 `description:"Workspace whose private chats the chunk is about, if any" json:"workspace,omitempty"`
	Chunk     []byte      `description:"Encrypted chunk (base64), up to 64 KiB"                   json:"chunk"               validate:"required,max=65536"`
}

// GetBackupChunksInput lists the caller's backup chunks.
type GetBackupChunksInput struct {
	auth.AuthenticatedUser

	After types.NullIDV7 `description:"Chunks after this one"       query:"after"`
	Limit int32          `description:"Number of chunks, up to 500" query:"limit" validate:"min=0,max=500"`
}

// PostRestoredInput announces that a device restored the caller's account
// from the backup.
type PostRestoredInput struct {
	auth.AuthenticatedUser

	Device types.IDV7 `description:"The device that restored the account" json:"device" validate:"required"`
}
