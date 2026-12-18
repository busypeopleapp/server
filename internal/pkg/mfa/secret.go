package mfa

import (
	"crypto/sha256"
	"encoding/hex"
)

// hashToken is the stored form of a token or recovery code: SHA-256, in
// hexadecimal. They are random and long enough not to need a slow hash.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
