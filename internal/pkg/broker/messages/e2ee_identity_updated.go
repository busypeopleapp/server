package messages

import "busypeople.tech/server/pkg/types"

// E2EE identity changes, in [E2EEIdentityUpdated.Change].
const (
	// E2EEIdentityNew is a new signing key: a new identity, its devices
	// revoked.
	E2EEIdentityNew = "identity"
	// E2EEDeviceAdded is a device added to an identity.
	E2EEDeviceAdded = "device_added"
	// E2EEDeviceRevoked is a device revoked.
	E2EEDeviceRevoked = "device_revoked"
	// E2EEAccountRestored is an account restored from its key backup by a
	// new device, every other one being lost.
	E2EEAccountRestored = "restored"
	// E2EEBackupSet is a key backup set up, or replaced by a new one.
	E2EEBackupSet = "backup_set"
	// E2EEBackupRemoved is a key backup deleted.
	E2EEBackupRemoved = "backup_removed"
)

// E2EEIdentityUpdated is published when a user's end-to-end encryption
// identity, devices or key backup change, so their private chats follow
// (system messages, removing revoked devices from groups) and their own
// sockets are told (an e2ee.updated frame).
type E2EEIdentityUpdated struct {
	UserID  types.IDV7     `json:"user_id"`
	Version int32          `json:"version"`
	Change  string         `json:"change"`
	Device  types.NullIDV7 `json:"device,omitzero"`
}

// NewE2EEIdentityUpdated creates an E2EEIdentityUpdated message.
func NewE2EEIdentityUpdated(user types.IDV7, version int32, change string, device types.NullIDV7) Message {
	return &E2EEIdentityUpdated{UserID: user, Version: version, Change: change, Device: device}
}

// GetType returns the type of the message.
func (m *E2EEIdentityUpdated) GetType() Type {
	return TypeE2EEIdentityUpdated
}
