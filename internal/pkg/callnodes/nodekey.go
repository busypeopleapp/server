package callnodes

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"regexp"
)

// NodeKeyPrefix starts every node key.
const NodeKeyPrefix = "bpn_"

// nodeKeyFormat is a node key: 32 random bytes at least, URL-safe.
var nodeKeyFormat = regexp.MustCompile(`^` + NodeKeyPrefix + `[A-Za-z0-9_-]{43,256}$`)

// newNodeKey is a new key for a node.
func newNodeKey() string {
	random := make([]byte, 32)
	_, _ = rand.Read(random)
	return NodeKeyPrefix + base64.RawURLEncoding.EncodeToString(random)
}

// hashNodeKey is what the database holds of a node key. Its randomness
// makes a slow hash useless.
func hashNodeKey(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}
