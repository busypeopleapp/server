package e2ee

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"

	"github.com/google/uuid"
)

// linkVersion is the first byte of a sealed link payload.
const linkVersion = 0x01

// linkInfo is the HKDF info of a link's key.
const linkInfo = "busypeople e2ee device link v1"

// LinkCode is the code a new device shows to link it: base64url without
// padding of the link id (16 bytes) and the link's X25519 public key (32
// bytes).
func LinkCode(link uuid.UUID, linkKey *ecdh.PublicKey) string {
	return base64.RawURLEncoding.EncodeToString(append(link[:], linkKey.Bytes()...))
}

// ParseLinkCode reads a link code back to its link and key
// ([ErrInvalidLinkCode]).
func ParseLinkCode(code string) (uuid.UUID, *ecdh.PublicKey, error) {
	raw, err := base64.RawURLEncoding.DecodeString(code)
	if err != nil || len(raw) != 16+32 {
		return uuid.Nil, nil, ErrInvalidLinkCode
	}
	key, err := ecdh.X25519().NewPublicKey(raw[16:])
	if err != nil {
		return uuid.Nil, nil, ErrInvalidLinkCode
	}
	link, _ := uuid.FromBytes(raw[:16])
	return link, key, nil
}

// Fingerprint is what the two devices compare: 12 digits, the first 6 bytes
// of SHA-256 of the link key as a big-endian number, modulo 10¹², padded
// with zeros. The apps show it with spaces.
func Fingerprint(linkKey *ecdh.PublicKey) string {
	sum := sha256.Sum256(linkKey.Bytes())
	var b [8]byte
	copy(b[2:], sum[:6])
	return fmt.Sprintf("%012d", binary.BigEndian.Uint64(b[:])%1_000_000_000_000)
}

// SealLink seals what an existing device sends to a new one (the user's
// signing secret key) to the link's key: version 0x01, the sender's
// ephemeral X25519 key (32 bytes), a nonce (12 bytes), then AES-256-GCM of
// the payload with the HKDF-SHA256 of the shared secret (salt the
// ephemeral key then the link key, info "busypeople e2ee device link v1").
func SealLink(linkKey *ecdh.PublicKey, payload []byte) ([]byte, error) {
	ephemeral, err := ecdh.X25519().GenerateKey(nil)
	if err != nil {
		return nil, fmt.Errorf("e2ee: %w", err)
	}
	key, err := linkAEADKey(ephemeral, linkKey, ephemeral.PublicKey(), linkKey)
	if err != nil {
		return nil, err
	}
	sealed, err := seal(key, payload, nil)
	if err != nil {
		return nil, err
	}
	out := append([]byte{linkVersion}, ephemeral.PublicKey().Bytes()...)
	return append(out, sealed...), nil
}

// OpenLink opens what [SealLink] made with the link's secret key
// ([ErrOpen]).
func OpenLink(linkSecret *ecdh.PrivateKey, sealed []byte) ([]byte, error) {
	if len(sealed) < 1+32 || sealed[0] != linkVersion {
		return nil, ErrOpen
	}
	ephemeral, err := ecdh.X25519().NewPublicKey(sealed[1:33])
	if err != nil {
		return nil, ErrOpen
	}
	key, err := linkAEADKey(linkSecret, ephemeral, ephemeral, linkSecret.PublicKey())
	if err != nil {
		return nil, err
	}
	return open(key, sealed[33:], nil)
}

// linkAEADKey is the HKDF-SHA256 of the shared secret of priv and peer,
// salted with the sender's ephemeral key then the link key.
func linkAEADKey(priv *ecdh.PrivateKey, peer, sender, linkKey *ecdh.PublicKey) ([]byte, error) {
	shared, err := priv.ECDH(peer)
	if err != nil {
		return nil, ErrOpen
	}
	salt := append(sender.Bytes(), linkKey.Bytes()...)
	key, err := hkdf.Key(sha256.New, shared, salt, linkInfo, KeySize)
	if err != nil {
		return nil, fmt.Errorf("e2ee: %w", err)
	}
	return key, nil
}
