package e2ee

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/thomas-vilte/mls-go/ciphersuite"
	"github.com/thomas-vilte/mls-go/credentials"
	"github.com/thomas-vilte/mls-go/framing"
	"github.com/thomas-vilte/mls-go/group"
	"github.com/thomas-vilte/mls-go/keypackages"
)

// CipherSuite is the MLS cipher suite of every group:
// MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519.
const CipherSuite = ciphersuite.MLS128DHKEMX25519

// KeyPackage is a one-time key package of a device: the MLS message it
// uploads, and the private keys it keeps to join from a welcome made for it.
type KeyPackage struct {
	// Encoded is the MLS message (key package wire format), as uploaded.
	Encoded []byte
	Private PrivateKeyPackage
}

// PrivateKeyPackage is the private part of a key package: its HPKE init
// key, its leaf's HPKE key, and the device's signature key (the 32-byte
// Ed25519 seed).
type PrivateKeyPackage struct {
	InitKey       []byte
	EncryptionKey []byte
	SignatureKey  []byte
}

// NewKeyPackage returns a new key package of the device: its leaf's
// credential is the device credential, and the device's key signs it.
// Like the web's, it has no expiry.
func NewKeyPackage(device Device) (KeyPackage, error) {
	cred := &credentials.CredentialWithKey{
		Credential:        credentials.NewBasicCredential(device.Credential()),
		Ed25519PrivateKey: device.Key,
		SignatureKeyBytes: device.PublicKey(),
	}
	kp, priv, err := keypackages.Generate(cred, CipherSuite, keypackages.WithLifetime(0, math.MaxInt64))
	if err != nil {
		return KeyPackage{}, fmt.Errorf("e2ee: generating a key package: %w", err)
	}
	msg := framing.MLSMessage{KeyPackage: kp.Marshal()}
	return KeyPackage{
		Encoded: msg.Marshal(),
		Private: PrivateKeyPackage{
			InitKey:       priv.InitKey.Bytes(),
			EncryptionKey: priv.EncryptionKey.Bytes(),
			SignatureKey:  device.Key.Seed(),
		},
	}, nil
}

// ReadKeyPackage checks a key package and returns the device it is of
// ([ErrInvalidKeyPackage]): a valid key package of the cipher suite, whose
// leaf has a device credential naming the key that signs it.
func ReadKeyPackage(encoded []byte) (uuid.UUID, ed25519.PublicKey, error) {
	kp, err := decodeKeyPackage(encoded)
	if err != nil {
		return uuid.Nil, nil, err
	}
	return deviceOfLeaf(kp.LeafNode.Credential, kp.LeafNode.SignatureKeyBytes, ErrInvalidKeyPackage)
}

// decodeKeyPackage reads and validates a key package's MLS message.
func decodeKeyPackage(encoded []byte) (*keypackages.KeyPackage, error) {
	msg, err := framing.UnmarshalMLSMessage(encoded)
	if err != nil || msg.KeyPackage == nil {
		return nil, ErrNotMLS
	}
	kp, err := keypackages.UnmarshalKeyPackage(msg.KeyPackage)
	if err != nil || kp.LeafNode == nil {
		return nil, ErrInvalidKeyPackage
	}
	if err = group.ValidateAddKeyPackage(kp, CipherSuite); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidKeyPackage, err)
	}
	return kp, nil
}

// deviceOfLeaf reads a leaf's device credential, which must name the key
// that signs the leaf (fail otherwise).
func deviceOfLeaf(cred *credentials.Credential, signatureKey []byte, fail error) (uuid.UUID, ed25519.PublicKey, error) {
	if cred == nil || cred.CredentialType != credentials.BasicCredential {
		return uuid.Nil, nil, fail
	}
	user, deviceKey, err := ParseCredential(cred.Identity)
	if err != nil || !bytes.Equal(deviceKey, signatureKey) {
		return uuid.Nil, nil, fail
	}
	return user, deviceKey, nil
}

// privateKeys is the private part as mls-go takes it.
func (p PrivateKeyPackage) privateKeys() (*keypackages.KeyPackagePrivateKeys, error) {
	initKey, err := ecdh.X25519().NewPrivateKey(p.InitKey)
	if err != nil {
		return nil, fmt.Errorf("e2ee: init key: %w", err)
	}
	encKey, err := ecdh.X25519().NewPrivateKey(p.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("e2ee: encryption key: %w", err)
	}
	if len(p.SignatureKey) != ed25519.SeedSize {
		return nil, fmt.Errorf("e2ee: signature key of %d bytes", len(p.SignatureKey))
	}
	return &keypackages.KeyPackagePrivateKeys{
		InitKey:             initKey,
		EncryptionKey:       encKey,
		Ed25519SignatureKey: ed25519.NewKeyFromSeed(p.SignatureKey),
	}, nil
}
