// Package roomtoken holds what lets a device into a call: the room tokens
// that the API signs and an SFU checks, and the credentials of the TURN
// servers. It reads no setting and no database: the SFU and TURN servers
// use it with the keys the API gives them. See README.md.
package roomtoken

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"busypeople.tech/server/pkg/types"
)

// ErrInvalid is returned for a room token that is malformed, wrongly
// signed, expired, signed with an unknown key or meant for another SFU.
var ErrInvalid = errors.New("invalid room token")

const (
	// TTL is how long the tokens and the TURN credentials of a member last:
	// enough to join, not to keep using them for days.
	TTL = time.Hour
	// GuestTTL is the same for a guest from outside the workspace.
	GuestTTL = 10 * time.Minute
)

// Claims are what a room token grants: a device of a user joins a call on
// an SFU.
type Claims struct {
	// Node is the only SFU that accepts the token.
	Node types.IDV7 `json:"node"`
	// KeyID is the key that signed the token, set by [Sign].
	KeyID     string     `json:"kid"`
	Workspace types.IDV7 `json:"ws"`
	// Chat is the call's; none for a call of a calendar event.
	Chat   types.IDV7 `json:"chat,omitzero"`
	Call   types.IDV7 `json:"call"`
	User   types.IDV7 `json:"user"`
	Device string     `json:"device"`
	Kind   string     `json:"kind"`
	// Guest tells User is a guest, from outside the workspace.
	Guest bool `json:"guest,omitempty"`
	// Bot is the presence of an integration's bot in the call, whose User it
	// is; none for a person. The SFU sends a bot the audio of those who
	// accepted it, and takes nothing from it.
	Bot types.IDV7 `json:"bot,omitzero"`
	// IssuedAt is when a guest's token was signed, a Unix time in
	// milliseconds: one signed before they left or lost access is refused.
	IssuedAt int64 `json:"iat,omitempty"`
	// MaxPeople is the most people in the call's room, the workspace's
	// limit when the token was signed; 0: no limit.
	MaxPeople int64 `json:"max,omitempty"`
	// EndsAt is when the room ends, a Unix time in seconds, as the
	// workspace runs out of its monthly call hours; 0: no limit.
	EndsAt int64 `json:"ends,omitempty"`
	// ExpiresAt is a Unix time, in seconds.
	ExpiresAt int64 `json:"exp"`
}

// Sign signs claims with a key: the base64url JSON claims, a dot, and the
// base64url Ed25519 signature of the first part.
func Sign(keyID string, key ed25519.PrivateKey, c Claims) (string, error) {
	c.KeyID = keyID
	payload, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("failed to encode room claims: %w", err)
	}
	head := base64.RawURLEncoding.EncodeToString(payload)
	return head + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(head))), nil
}

// Verify checks a room token given to the SFU `node`, with the public keys
// it holds by identifier, and returns its claims.
func Verify(keys map[string]ed25519.PublicKey, node types.IDV7, token string, now time.Time) (Claims, error) {
	head, tail, ok := strings.Cut(token, ".")
	if !ok {
		return Claims{}, ErrInvalid
	}
	signature, err := base64.RawURLEncoding.DecodeString(tail)
	if err != nil {
		return Claims{}, ErrInvalid
	}
	payload, err := base64.RawURLEncoding.DecodeString(head)
	if err != nil {
		return Claims{}, ErrInvalid
	}
	// The claims name their key: nothing of them is used before the
	// signature is checked.
	var c Claims
	if err = json.Unmarshal(payload, &c); err != nil {
		return Claims{}, ErrInvalid
	}
	key := keys[c.KeyID]
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte(head), signature) {
		return Claims{}, ErrInvalid
	}
	if node.Zero() || c.Node != node || now.Unix() >= c.ExpiresAt {
		return Claims{}, ErrInvalid
	}
	return c, nil
}
