package e2ee

import (
	"time"

	module "busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/types"
)

// DeviceOutput is a device of a user.
type DeviceOutput struct {
	ID              types.IDV7 `json:"id"               validate:"required"`
	User            types.IDV7 `json:"user"             validate:"required" description:"Its user"`
	Name            string     `json:"name"             validate:"required" description:"Device name"`
	Credential      []byte     `json:"credential"       validate:"required" description:"MLS credential (base64)"`
	Signature       []byte     `json:"signature"        validate:"required" description:"Signature of the credential by the user's signing key (base64); clients refuse devices it does not verify"`
	IdentityVersion uint32     `json:"identity_version" validate:"required" description:"Identity version that signed it"`
	CreatedAt       time.Time  `json:"created_at"       validate:"required"`
}

// IdentityOutput is a user's identity and active devices.
type IdentityOutput struct {
	User       types.IDV7     `json:"user"        validate:"required"`
	SigningKey []byte         `json:"signing_key" validate:"required" description:"Ed25519 public key (base64)"`
	Version    uint32         `json:"version"     validate:"required" description:"Increments with every new signing key"`
	ChangedAt  time.Time      `json:"changed_at"  validate:"required" description:"When the signing key last changed"`
	Devices    []DeviceOutput `json:"devices"     validate:"required" description:"Active devices"`
}

// IdentitiesOutput is the identities of several users.
type IdentitiesOutput struct {
	List []IdentityOutput `json:"list" description:"Identities, by user; users without an identity or sharing no workspace with the caller are left out" validate:"required"`
}

// KeyPackagesCountOutput tells how many key packages a device has left.
type KeyPackagesCountOutput struct {
	Count uint64 `json:"count" description:"One-time key packages left"`
}

// ClaimedKeyPackageOutput is a key package taken for a device.
type ClaimedKeyPackageOutput struct {
	User       types.IDV7 `json:"user"        validate:"required"`
	Device     types.IDV7 `json:"device"      validate:"required"`
	KeyPackage []byte     `json:"key_package" validate:"required" description:"MLS KeyPackage (base64)"`
	LastResort bool       `json:"last_resort"                     description:"The device's last-resort key package, reused"`
}

// ClaimOutput lists claimed key packages.
type ClaimOutput struct {
	List []ClaimedKeyPackageOutput `json:"list" description:"A key package per active device; devices without any are left out" validate:"required"`
}

// LinkOutput is a device link.
type LinkOutput struct {
	ID        types.IDV7 `json:"id"         validate:"required"`
	PublicKey []byte     `json:"public_key" validate:"required" description:"Ephemeral X25519 public key of the new device (base64)"`
	Answered  bool       `json:"answered"                       description:"Whether an existing device posted the payload"`
	ExpiresAt time.Time  `json:"expires_at" validate:"required"`
}

// PayloadOutput is the payload of a device link.
type PayloadOutput struct {
	Payload []byte `json:"payload" validate:"required" description:"The signing key, encrypted to the link's public key (base64)"`
}

// VerificationOutput is a peer the caller verified.
type VerificationOutput struct {
	Peer            types.IDV7 `json:"peer"             validate:"required"`
	IdentityVersion uint32     `json:"identity_version" validate:"required" description:"The peer's identity version verified"`
	VerifiedAt      time.Time  `json:"verified_at"      validate:"required"`
	Changed         bool       `json:"changed"                              description:"The peer's identity changed since: the mark lapsed"`
}

// VerificationsOutput lists verifications.
type VerificationsOutput struct {
	List []VerificationOutput `json:"list" description:"Verified peers, most recent first" validate:"required"`
}

func getDeviceOutput(d module.Device) DeviceOutput {
	return DeviceOutput{
		ID: d.ID, User: d.User, Name: d.Name, Credential: d.Credential, Signature: d.Signature,
		IdentityVersion: numbers.Unsigned[uint32](d.IdentityVersion), CreatedAt: d.CreatedAt,
	}
}

func getIdentityOutput(i module.Identity) IdentityOutput {
	out := IdentityOutput{
		User: i.User, SigningKey: i.SigningKey, Version: numbers.Unsigned[uint32](i.Version), ChangedAt: i.ChangedAt,
		Devices: make([]DeviceOutput, 0, len(i.Devices)),
	}
	for _, d := range i.Devices {
		out.Devices = append(out.Devices, getDeviceOutput(d))
	}
	return out
}

func getLinkOutput(l module.DeviceLink) LinkOutput {
	return LinkOutput{ID: l.ID, PublicKey: l.PublicKey, Answered: l.Answered, ExpiresAt: l.ExpiresAt}
}

// BackupOutput is the caller's key backup.
type BackupOutput struct {
	Version        uint32    `json:"version"         validate:"required" description:"Version of the backup key; a new key empties the backup"`
	RecoveryWrap   []byte    `json:"recovery_wrap"   validate:"required" description:"Backup key wrapped by the recovery key (base64)"`
	PasswordWrap   []byte    `json:"password_wrap"   validate:"required" description:"Backup key wrapped by the master password (base64)"`
	PasswordMethod string    `json:"password_method" validate:"required" description:"How devices derive the master password"`
	PasswordParams []byte    `json:"password_params" validate:"required" description:"Parameters of the derivation (base64)"`
	ChunksCount    uint64    `json:"chunks_count"                        description:"Number of chunks"`
	SizeBytes      uint64    `json:"size_bytes"                          description:"Size of the chunks, in bytes"`
	CreatedAt      time.Time `json:"created_at"      validate:"required"`
	UpdatedAt      time.Time `json:"updated_at"      validate:"required"`
}

// BackupChunkOutput is an encrypted chunk of a backup.
type BackupChunkOutput struct {
	ID        types.IDV7  `json:"id"                  validate:"required"`
	Workspace *types.IDV7 `json:"workspace,omitempty"                     description:"Workspace whose private chats it is about"`
	Chunk     []byte      `json:"chunk"               validate:"required" description:"Encrypted chunk (base64)"`
	CreatedAt time.Time   `json:"created_at"          validate:"required"`
}

// BackupChunksOutput is a page of backup chunks.
type BackupChunksOutput struct {
	List     []BackupChunkOutput `json:"list"               validate:"required" description:"Chunks, oldest first"`
	Withheld []types.IDV7        `json:"withheld,omitempty"                     description:"Workspaces whose chunks are withheld: they do not allow restoring private chats"`
}

func getBackupOutput(b module.Backup) BackupOutput {
	return BackupOutput{
		Version:        numbers.Unsigned[uint32](b.Version),
		RecoveryWrap:   b.RecoveryWrap,
		PasswordWrap:   b.PasswordWrap,
		PasswordMethod: b.PasswordMethod,
		PasswordParams: b.PasswordParams,
		ChunksCount:    numbers.Unsigned[uint64](b.ChunksCount),
		SizeBytes:      numbers.Unsigned[uint64](b.SizeBytes),
		CreatedAt:      b.CreatedAt,
		UpdatedAt:      b.UpdatedAt,
	}
}

func getBackupChunkOutput(c module.BackupChunk) BackupChunkOutput {
	return BackupChunkOutput{ID: c.ID, Workspace: c.Workspace, Chunk: c.Chunk, CreatedAt: c.CreatedAt}
}

// PasswordPolicyOutput is what the caller's master password must meet.
type PasswordPolicyOutput struct {
	MinEntropyBits int64 `json:"min_entropy_bits" description:"Minimum entropy of the master password, in bits, computed like login passwords: the strictest of the caller's workspaces"`
	AllowCommon    bool  `json:"allow_common"     description:"Whether a common password is allowed: never"`
}
