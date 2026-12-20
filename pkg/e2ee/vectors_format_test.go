package e2ee_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
)

// The shared test vectors, format 1: the web's packages/lib/src/e2ee/vectors
// README is the reference.

const (
	vectorsFormat = 1
	vectorsSuite  = "MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519"
)

// b64 is bytes in a vector: base64url without padding.
type b64 []byte

type vectorFile struct {
	Format    int               `json:"format"`
	Generator string            `json:"generator"`
	Suite     string            `json:"suite"`
	Vectors   []json.RawMessage `json:"vectors"`
}

type vectorHead struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type credentialVector struct {
	vectorHead

	UserID           string `json:"user_id"`
	SigningKey       b64    `json:"signing_key"`
	SigningKeySecret b64    `json:"signing_key_secret"`
	DeviceKey        b64    `json:"device_key"`
	Credential       b64    `json:"credential"`
	Signature        b64    `json:"signature"`
}

type keyPackageVector struct {
	vectorHead

	UserID          string `json:"user_id"`
	DeviceKey       b64    `json:"device_key"`
	DeviceKeySecret b64    `json:"device_key_secret"`
	KeyPackage      b64    `json:"key_package"`
}

type vectorMember struct {
	Leaf      int    `json:"leaf"`
	UserID    string `json:"user_id"`
	DeviceKey b64    `json:"device_key"`
}

type vectorPrivateKeyPackage struct {
	InitPrivateKey      b64 `json:"init_private_key"`
	HPKEPrivateKey      b64 `json:"hpke_private_key"`
	SignaturePrivateKey b64 `json:"signature_private_key"`
}

type groupVector struct {
	vectorHead

	KeyPackage        b64                     `json:"key_package"`
	PrivateKeyPackage vectorPrivateKeyPackage `json:"private_key_package"`
	Welcome           b64                     `json:"welcome"`
	Commits           []b64                   `json:"commits"`
	GroupID           b64                     `json:"group_id"`
	Epoch             uint64                  `json:"epoch"`
	Members           []vectorMember          `json:"members"`
	ReadKey           b64                     `json:"read_key"`
}

type sealedMessageVector struct {
	vectorHead

	ChatID          string          `json:"chat_id"`
	MessageID       string          `json:"message_id"`
	Epoch           uint64          `json:"epoch"`
	ReadKey         b64             `json:"read_key"`
	SenderUserID    string          `json:"sender_user_id"`
	SenderDeviceKey b64             `json:"sender_device_key"`
	Content         json.RawMessage `json:"content"`
	Sealed          b64             `json:"sealed"`
}

type sealedFileVector struct {
	vectorHead

	FileKey   b64 `json:"file_key"`
	Plaintext b64 `json:"plaintext"`
	Sealed    b64 `json:"sealed"`
}

type argon2idSettings struct {
	MemoryKiB   uint32 `json:"memory_kib"`
	Iterations  uint32 `json:"iterations"`
	Parallelism uint8  `json:"parallelism"`
	Salt        b64    `json:"salt"`
}

type backupChunkVector struct {
	vectorHead

	BackupKey           b64              `json:"backup_key"`
	Chunk               b64              `json:"chunk"`
	Entries             json.RawMessage  `json:"entries"`
	RecoveryKey         b64              `json:"recovery_key"`
	RecoveryText        string           `json:"recovery_text"`
	BackupKeyByRecovery b64              `json:"backup_key_by_recovery"`
	Password            string           `json:"password"`
	Argon2id            argon2idSettings `json:"argon2id"`
	PasswordParams      b64              `json:"password_params"`
	PasswordKey         b64              `json:"password_key"`
	BackupKeyByPassword b64              `json:"backup_key_by_password"`
}

type linkPayloadVector struct {
	vectorHead

	LinkID        string `json:"link_id"`
	LinkKey       b64    `json:"link_key"`
	LinkKeySecret b64    `json:"link_key_secret"`
	Code          string `json:"code"`
	Fingerprint   string `json:"fingerprint"`
	Payload       b64    `json:"payload"`
	Sealed        b64    `json:"sealed"`
}

type safetyCodeVector struct {
	vectorHead

	UserA string `json:"user_a"`
	KeyA  b64    `json:"key_a"`
	UserB string `json:"user_b"`
	KeyB  b64    `json:"key_b"`
	Code  string `json:"code"`
}

func (b b64) MarshalJSON() ([]byte, error) {
	return json.Marshal(base64.RawURLEncoding.EncodeToString(b))
}

func (b *b64) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	out, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return fmt.Errorf("not base64url without padding: %w", err)
	}
	*b = out
	return nil
}

// readVectors reads a vector file and checks its header.
func readVectors(path string) (vectorFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return vectorFile{}, err
	}
	var f vectorFile
	if err = json.Unmarshal(raw, &f); err != nil {
		return vectorFile{}, err
	}
	if f.Format != vectorsFormat || f.Suite != vectorsSuite {
		return vectorFile{}, fmt.Errorf(
			"format %d, suite %q: not format %d of %s",
			f.Format,
			f.Suite,
			vectorsFormat,
			vectorsSuite,
		)
	}
	return f, nil
}
