package e2ee

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// crockford is Crockford's base32 alphabet: no I, L, O nor U.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// PasswordParams are the argon2id settings of a master password, as the
// server stores them (see [PasswordParams.Encode]).
type PasswordParams struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
	Salt        []byte
}

// Bytes is bytes in a backup chunk's JSON: {"$b": "<standard base64>"}.
type Bytes []byte

// IdentityEntry is a backup entry with the user's signing secret key.
type IdentityEntry struct {
	// T is "identity".
	T         string `json:"t"`
	SecretKey Bytes  `json:"secretKey"`
	Version   int    `json:"version"`
}

// EpochsEntry is a backup entry with a chat's read keys.
type EpochsEntry struct {
	// T is "epochs".
	T    string `json:"t"`
	Chat string `json:"chat"`
	// Epochs are by epoch key: "<epoch>" in a group's first generation,
	// "<generation>:<epoch>" after.
	Epochs map[string]BackupEpoch `json:"epochs"`
}

// BackupEpoch is an epoch's read key and who was in it.
type BackupEpoch struct {
	Key     Bytes          `json:"key"`
	Members []BackupMember `json:"members"`
}

// BackupMember is a device of an epoch.
type BackupMember struct {
	DeviceKey Bytes  `json:"deviceKey"`
	UserID    string `json:"userId"`
}

// SealChunk seals a chunk of the key backup (its JSON) with the backup key,
// or the backup key itself with the recovery key or the password's key: a
// nonce (12 bytes), then the ciphertext and its tag.
func SealChunk(key, plaintext []byte) ([]byte, error) {
	return seal(key, plaintext, nil)
}

// OpenChunk opens what [SealChunk] made ([ErrOpen]).
func OpenChunk(key, sealed []byte) ([]byte, error) {
	return open(key, sealed, nil)
}

// PasswordKey derives the key of a master password: argon2id (version
// 0x13, no secret, no associated data) of its UTF-8 bytes, 32 bytes.
func PasswordKey(password string, p PasswordParams) []byte {
	return argon2.IDKey([]byte(password), p.Salt, p.Iterations, p.MemoryKiB, p.Parallelism, KeySize)
}

// Encode is the settings as the server stores them: the UTF-8 JSON
// {"m", "p", "salt", "t"}, the salt in standard base64.
func (p PasswordParams) Encode() []byte {
	out, _ := json.Marshal(passwordParamsJSON{
		M:    p.MemoryKiB,
		P:    p.Parallelism,
		Salt: base64.StdEncoding.EncodeToString(p.Salt),
		T:    p.Iterations,
	})
	return out
}

// ParsePasswordParams reads what [PasswordParams.Encode] made
// ([ErrInvalidPasswordParams]).
func ParsePasswordParams(encoded []byte) (PasswordParams, error) {
	var j passwordParamsJSON
	if err := json.Unmarshal(encoded, &j); err != nil {
		return PasswordParams{}, ErrInvalidPasswordParams
	}
	salt, err := base64.StdEncoding.DecodeString(j.Salt)
	if err != nil || j.M == 0 || j.T == 0 || j.P == 0 || len(salt) == 0 {
		return PasswordParams{}, ErrInvalidPasswordParams
	}
	return PasswordParams{MemoryKiB: j.M, Iterations: j.T, Parallelism: j.P, Salt: salt}, nil
}

// RecoveryText writes a recovery key as the user keeps it: Crockford's
// base32 (the bits read from the first byte's highest), in groups of 4
// joined by "-".
func RecoveryText(key []byte) string {
	var b strings.Builder
	var acc uint32
	bits, n := 0, 0
	put := func(v uint32) {
		if n > 0 && n%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(crockford[v&31])
		n++
	}
	for _, c := range key {
		acc = acc<<8 | uint32(c)
		bits += 8
		for bits >= 5 {
			put(acc >> (bits - 5))
			bits -= 5
		}
	}
	if bits > 0 {
		put(acc << (5 - bits))
	}
	return b.String()
}

// ParseRecoveryText reads a recovery text back to its key of [KeySize]
// bytes ([ErrInvalidRecoveryText]), whatever its case, spaces and dashes,
// with O, I and L read as 0, 1 and 1.
func ParseRecoveryText(text string) ([]byte, error) {
	var acc uint32
	bits := 0
	out := make([]byte, 0, KeySize)
	for _, r := range strings.ToUpper(text) {
		switch r {
		case ' ', '-':
			continue
		case 'O':
			r = '0'
		case 'I', 'L':
			r = '1'
		}
		v := strings.IndexRune(crockford, r)
		if v < 0 {
			return nil, ErrInvalidRecoveryText
		}
		acc = acc<<5 | uint32(v)
		bits += 5
		if bits >= 8 {
			out = append(out, byte(acc>>(bits-8)))
			bits -= 8
		}
	}
	// What is left is padding, made of zeros.
	if len(out) != KeySize || bits >= 5 || acc&(1<<bits-1) != 0 {
		return nil, ErrInvalidRecoveryText
	}
	return out, nil
}

// MarshalJSON writes the bytes as {"$b": "<standard base64>"}.
func (b Bytes) MarshalJSON() ([]byte, error) {
	out, err := json.Marshal(map[string]string{"$b": base64.StdEncoding.EncodeToString(b)})
	if err != nil {
		return nil, fmt.Errorf("e2ee: %w", err)
	}
	return out, nil
}

// UnmarshalJSON reads {"$b": "<standard base64>"}.
func (b *Bytes) UnmarshalJSON(data []byte) error {
	var v struct {
		B *string `json:"$b"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("e2ee: %w", err)
	}
	if v.B == nil {
		return errors.New("e2ee: bytes without $b")
	}
	out, err := base64.StdEncoding.DecodeString(*v.B)
	if err != nil {
		return fmt.Errorf("e2ee: %w", err)
	}
	*b = out
	return nil
}

// passwordParamsJSON is [PasswordParams] as stored.
type passwordParamsJSON struct {
	M    uint32 `json:"m"`
	P    uint8  `json:"p"`
	Salt string `json:"salt"`
	T    uint32 `json:"t"`
}
