package storer

import (
	"crypto/rand"
	"encoding/hex"
)

// startupCheckPrefix is shared by every driver's startup probe so a
// failed run that leaks a probe object is easy to spot in a bucket or
// directory listing.
const startupCheckPrefix = ".busypeople-startup-check-"

// startupCheckKey builds a per-process probe path. The leading prefix
// makes the object easy to spot in a bucket or directory listing if a
// probe ever fails to clean up after itself (e.g. crash between put
// and delete).
func startupCheckKey() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return startupCheckPrefix + hex.EncodeToString(b[:]), nil
}
