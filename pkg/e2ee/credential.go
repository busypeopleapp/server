package e2ee

import (
	"bytes"
	"crypto/ed25519"

	"github.com/google/uuid"
)

// credentialPrefix starts a device credential.
const credentialPrefix = "BP-MLS-1"

// credentialSize is a device credential's size: the prefix, the user id
// and the device key.
const credentialSize = len(credentialPrefix) + 16 + ed25519.PublicKeySize

// Device is one device of a user: its MLS signature key, which signs its
// key packages, leaves and messages.
type Device struct {
	User uuid.UUID
	Key  ed25519.PrivateKey
}

// NewDevice returns a device of the user with a new random key.
func NewDevice(user uuid.UUID) Device {
	_, key, _ := ed25519.GenerateKey(nil)
	return Device{User: user, Key: key}
}

// PublicKey is the device's MLS signature public key.
func (d Device) PublicKey() ed25519.PublicKey {
	pub, _ := d.Key.Public().(ed25519.PublicKey)
	return pub
}

// Credential is the device's credential ([DeviceCredential]).
func (d Device) Credential() []byte {
	return DeviceCredential(d.User, d.PublicKey())
}

// DeviceCredential is the MLS credential of a device: "BP-MLS-1" (ASCII),
// the user id (16 bytes), the device's MLS signature public key (32 bytes).
// The user's signing key signs it ([SignCredential]): peers trust only the
// devices their user signed.
func DeviceCredential(user uuid.UUID, deviceKey ed25519.PublicKey) []byte {
	out := make([]byte, 0, credentialSize)
	out = append(out, credentialPrefix...)
	out = append(out, user[:]...)
	return append(out, deviceKey...)
}

// ParseCredential reads a device credential back to its user and device
// key ([ErrInvalidCredential]).
func ParseCredential(credential []byte) (uuid.UUID, ed25519.PublicKey, error) {
	if len(credential) != credentialSize || !bytes.HasPrefix(credential, []byte(credentialPrefix)) {
		return uuid.Nil, nil, ErrInvalidCredential
	}
	rest := credential[len(credentialPrefix):]
	user, _ := uuid.FromBytes(rest[:16])
	return user, bytes.Clone(rest[16:]), nil
}

// SignCredential signs a device credential with the user's signing key
// (Ed25519).
func SignCredential(signingKey ed25519.PrivateKey, credential []byte) []byte {
	return ed25519.Sign(signingKey, credential)
}

// VerifyCredential checks a device credential and its signature by the
// user's signing public key, and returns the device's key
// ([ErrInvalidCredential]). A device of another user than the one expected
// is refused.
func VerifyCredential(
	signingKey ed25519.PublicKey,
	user uuid.UUID,
	credential, signature []byte,
) (ed25519.PublicKey, error) {
	got, deviceKey, err := ParseCredential(credential)
	if err != nil {
		return nil, err
	}
	if got != user || len(signingKey) != ed25519.PublicKeySize ||
		!ed25519.Verify(signingKey, credential, signature) {
		return nil, ErrInvalidCredential
	}
	return deviceKey, nil
}
