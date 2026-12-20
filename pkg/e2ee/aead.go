package e2ee

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
)

// KeySize is the size of every symmetric key: AES-256-GCM.
const KeySize = 32

// nonceSize is AES-GCM's nonce size.
const nonceSize = 12

// NewKey returns a random symmetric key ([KeySize] bytes).
func NewKey() []byte {
	return randomBytes(KeySize)
}

// seal is AES-256-GCM: a random nonce, then the ciphertext and its tag.
func seal(key, plaintext, ad []byte) ([]byte, error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := randomBytes(nonceSize)
	return aead.Seal(nonce, nonce, plaintext, ad), nil
}

// open opens what [seal] made ([ErrOpen]).
func open(key, sealed, ad []byte) ([]byte, error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < nonceSize+aead.Overhead() {
		return nil, ErrOpen
	}
	plaintext, err := aead.Open(nil, sealed[:nonceSize], sealed[nonceSize:], ad)
	if err != nil {
		return nil, ErrOpen
	}
	return plaintext, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("e2ee: key of %d bytes, not %d", len(key), KeySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("e2ee: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("e2ee: %w", err)
	}
	return aead, nil
}

// randomBytes returns n random bytes: [crypto/rand.Read] never fails.
func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
