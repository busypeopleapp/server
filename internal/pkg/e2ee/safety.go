package e2ee

import (
	"bytes"
	"crypto/sha512"
	"encoding/binary"
	"fmt"
	"strings"

	"busypeople.tech/server/pkg/types"
)

// Safety code parameters, as in Signal's numeric fingerprints.
const (
	safetyIterations = 5200
	safetyVersion    = 0
	// safetyChunks of 5 digits make a party's 30 digits.
	safetyChunks = 6
)

// SafetyCode is the 60-digit code two users compare to verify each other's
// identity: 30 digits derived from each party's signing key and user id,
// the party with the lower user id first. Clients compute it themselves;
// this is the reference implementation they must match.
//
// A party's digits: hash = SHA-512(version (2 bytes, big endian) || key ||
// user id (its 16 bytes)), then 5199 times hash = SHA-512(hash || key);
// each of the first six 5-byte chunks of the hash, as a big-endian
// integer modulo 100000, gives 5 digits.
func SafetyCode(userA types.IDV7, keyA []byte, userB types.IDV7, keyB []byte) string {
	a, b := partyDigits(userA, keyA), partyDigits(userB, keyB)
	if bytes.Compare(userA.ID[:], userB.ID[:]) > 0 {
		a, b = b, a
	}
	return a + b
}

func partyDigits(user types.IDV7, key []byte) string {
	h := sha512.New()
	_ = binary.Write(h, binary.BigEndian, uint16(safetyVersion))
	h.Write(key)
	h.Write(user.ID[:])
	sum := h.Sum(nil)
	for range safetyIterations - 1 {
		h.Reset()
		h.Write(sum)
		h.Write(key)
		sum = h.Sum(nil)
	}
	var out strings.Builder
	for j := range safetyChunks {
		chunk := sum[j*5 : j*5+5]
		v := uint64(chunk[0])<<32 | uint64(chunk[1])<<24 | uint64(chunk[2])<<16 | uint64(chunk[3])<<8 | uint64(chunk[4])
		fmt.Fprintf(&out, "%05d", v%100000)
	}
	return out.String()
}
