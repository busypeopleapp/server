package saasclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"
)

// HeaderName is the header that carries the token.
const HeaderName = "X-Saas-Token"

// TokenLifetime is how long a token is valid: below the instance's limit
// of one minute, minus its leeway for clock drift.
const TokenLifetime = 50 * time.Second

// ErrInvalidKey tells a private key could not be read.
var ErrInvalidKey = errors.New("invalid Ed25519 private key")

// ParsePrivateKey reads an Ed25519 private key: a PEM block ("PRIVATE KEY",
// PKCS #8, as `openssl genpkey -algorithm ed25519` writes it), or the
// base64 of its 32 bytes seed or 64 bytes key.
func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	s = strings.TrimSpace(s)
	if block, _ := pem.Decode([]byte(s)); block != nil {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidKey, err)
		}
		key, ok := parsed.(ed25519.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("%w: a %T, not an Ed25519 key", ErrInvalidKey, parsed)
		}
		return key, nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: neither PEM nor base64", ErrInvalidKey)
	}
	switch len(b) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(b), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(b), nil
	default:
		return nil, fmt.Errorf(
			"%w: %d bytes, not %d nor %d",
			ErrInvalidKey,
			len(b),
			ed25519.SeedSize,
			ed25519.PrivateKeySize,
		)
	}
}

// PublicKey is the public key of a private key, as the instance's
// saas.public_keys setting takes it: the base64 of its 32 bytes.
func PublicKey(key ed25519.PrivateKey) string {
	public, _ := key.Public().(ed25519.PublicKey) // an Ed25519 key's public key is one
	return base64.StdEncoding.EncodeToString(public)
}

// token signs a new token for audience, valid from now for TokenLifetime.
func token(key ed25519.PrivateKey, audience string, now time.Time) (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("failed to make a token id: %w", err)
	}
	claims, err := json.Marshal(struct {
		Audience string `json:"aud"`
		IssuedAt int64  `json:"iat"`
		Expires  int64  `json:"exp"`
		ID       string `json:"jti"`
	}{audience, now.Unix(), now.Add(TokenLifetime).Unix(), hex.EncodeToString(id)})
	if err != nil {
		return "", fmt.Errorf("failed to encode the token's claims: %w", err)
	}
	enc := base64.RawURLEncoding
	signed := enc.EncodeToString([]byte(`{"alg":"EdDSA","typ":"JWT"}`)) + "." + enc.EncodeToString(claims)
	return signed + "." + enc.EncodeToString(ed25519.Sign(key, []byte(signed))), nil
}
