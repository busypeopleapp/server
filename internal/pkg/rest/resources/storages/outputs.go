package storages

import (
	"encoding/json"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/types"
)

// StorageOutput represents a storage in REST responses.
//
// Settings is the driver-specific JSON blob with secrets stripped — the
// `secret_key` of an S3 storage or the `account_key` of an Azure Blob one
// never leaves the server.
type StorageOutput struct {
	ID        types.IDV7             `json:"id"`
	Name      string                 `json:"name"       description:"Storage display name"`
	Type      repository.StorageType `json:"type"       description:"Storage driver type"`
	IsDefault bool                   `json:"is_default" description:"Storage is the instance default"`
	UsedBytes uint64                 `json:"used_bytes" description:"Cumulative bytes accounted for in this storage"`
	Settings  string                 `json:"settings"   description:"Driver-specific settings as JSON (secrets redacted, unless revealed with sensitive)"`
	CreatedAt time.Time              `json:"created_at" description:"Date of storage creation"`
	UpdatedAt time.Time              `json:"updated_at" description:"Date of storage last update"`
}

// StoragesOutput represents a paginated list of storages in REST responses.
//
//nolint:revive // Name convention for resources
type StoragesOutput struct {
	List []StorageOutput `json:"list" description:"List of storages" validate:"required"`
}

func getStorageOutput(s *storage.Storage) StorageOutput {
	out := getStorageOutputWithSecrets(s)
	out.Settings = string(redactSettings(s.Type(), s.Settings()))
	return out
}

// getStorageOutputWithSecrets is the output of a storage with its settings
// as stored, secrets included: only for an instance admin asking for them.
func getStorageOutputWithSecrets(s *storage.Storage) StorageOutput {
	return StorageOutput{
		ID:        s.ID(),
		Name:      s.Name(),
		Type:      s.Type(),
		IsDefault: s.IsDefault(),
		UsedBytes: numbers.Unsigned[uint64](s.UsedBytes()),
		Settings:  string(s.Settings()),
		CreatedAt: s.CreatedAt(),
		UpdatedAt: s.UpdatedAt(),
	}
}

// redactSettings returns the driver settings with sensitive fields removed.
// Returns the input verbatim for types that have no secrets, or when the
// JSON cannot be parsed (the original bytes already came from the DB, so
// a parse failure here is a sign of a future schema mismatch — preserving
// the raw value lets operators still see what is stored).
func redactSettings(typ repository.StorageType, raw []byte) []byte {
	switch typ {
	case repository.StorageTypeS3:
		return redactS3Settings(raw)
	case repository.StorageTypeAzblob:
		return redactAzureBlobSettings(raw)
	case repository.StorageTypeLocal:
	}
	return raw
}

// redactAzureBlobSettings clears the account_key of Azure Blob settings.
func redactAzureBlobSettings(raw []byte) []byte {
	var s storer.AzureBlobSettings
	if err := json.Unmarshal(raw, &s); err != nil {
		return raw
	}
	s.AccountKey = ""
	out, err := json.Marshal(s)
	if err != nil {
		return raw
	}
	return out
}

// redactS3Settings clears the secret_key of S3 settings.
func redactS3Settings(raw []byte) []byte {
	var s storer.S3Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return raw
	}
	s.SecretKey = ""
	out, err := json.Marshal(s) //nolint:gosec // G117: AccessKey is the public key ID, the secret is cleared above.
	if err != nil {
		return raw
	}
	return out
}
