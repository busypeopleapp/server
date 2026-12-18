package settings

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// Crypt encrypts a setting value based on its sensitivity using AES-GCM.
// Output format: base64(nonce || ciphertext || tag).
func (i *Instance) Crypt(specs *Specs, value string) (string, error) {
	if !specs.Sensitive {
		return value, nil
	}

	block, err := aes.NewCipher(i.sensitiveKey)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(value), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt decrypts a setting value based on its sensitivity using AES-GCM.
// Expected format: base64(nonce || ciphertext || tag).
func (i *Instance) Decrypt(specs *Specs, value string) (string, error) {
	if !specs.Sensitive {
		return value, nil
	}

	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return "", fmt.Errorf("failed to b64 decode: %w", err)
	}

	block, err := aes.NewCipher(i.sensitiveKey)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", errors.New("ciphertext too short")
	}

	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", errors.New("decryption failed: invalid ciphertext or key")
	}

	return string(plaintext), nil
}
