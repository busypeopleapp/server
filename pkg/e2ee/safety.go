package e2ee

import (
	"bytes"
	"crypto/sha512"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const (
	// safetyVersion starts a party's first hash (2 bytes).
	safetyVersion = 0
	// safetyIterations is how many times a party's hash is taken.
	safetyIterations = 5200
	// safetyChunks is how many 5-digit chunks a party has.
	safetyChunks = 6
)

// SafetyCode is the code two users compare to verify each other's signing
// keys: 60 digits, 30 per user, the user with the lower id first, whichever
// order they are given in. The server's SafetyCode is the reference.
//
// A user's digits: hash = SHA-512(0x0000 || signing key || user id), then
// 5199 times hash = SHA-512(hash || signing key); each of the first six
// 5-byte chunks, as a big-endian number modulo 100000, gives 5 digits.
func SafetyCode(userA uuid.UUID, keyA []byte, userB uuid.UUID, keyB []byte) string {
	a, b := safetyDigits(userA, keyA), safetyDigits(userB, keyB)
	if bytes.Compare(userA[:], userB[:]) > 0 {
		a, b = b, a
	}
	return a + b
}

func safetyDigits(user uuid.UUID, key []byte) string {
	h := sha512.New()
	h.Write([]byte{safetyVersion >> 8, safetyVersion & 0xff})
	h.Write(key)
	h.Write(user[:])
	sum := h.Sum(nil)
	for range safetyIterations - 1 {
		h.Reset()
		h.Write(sum)
		h.Write(key)
		sum = h.Sum(nil)
	}
	var out strings.Builder
	for j := range safetyChunks {
		c := sum[j*5 : j*5+5]
		v := uint64(c[0])<<32 | uint64(c[1])<<24 | uint64(c[2])<<16 | uint64(c[3])<<8 | uint64(c[4])
		fmt.Fprintf(&out, "%05d", v%100000)
	}
	return out.String()
}
