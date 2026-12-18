package storage

import (
	"context"
	"encoding/json"
	"fmt"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

// ValidateSettings runs the same validation Create*/Update does — JSON
// decoding plus the driver's own settings parser plus, for drivers that
// have one, the live startup probe — without persisting anything. The UI
// uses it as a "test these settings" pre-flight before submitting a create
// or update form.
//
// settings may be:
//   - nil:               surfaces the driver's required-field error.
//   - []byte / [json.RawMessage] / string: forwarded verbatim as the JSON blob.
//   - any other value:   marshalled to JSON, then forwarded.
//
// Returns the underlying validation error wrapped under "invalid
// configuration". The check runs against a synthetic, never-persisted row.
func (i *Instance) ValidateSettings(
	ctx context.Context,
	typ repository.StorageType,
	settings any,
) error {
	raw, err := marshalSettings(settings)
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}

	if _, newErr := storer.New(ctx, &repository.Storage{
		Name:     "validation",
		Type:     typ,
		Settings: raw,
	}); newErr != nil {
		return fmt.Errorf("invalid configuration: %w", newErr)
	}
	return nil
}

func marshalSettings(settings any) ([]byte, error) {
	switch s := settings.(type) {
	case nil:
		return nil, nil
	case []byte:
		return s, nil
	case json.RawMessage:
		return []byte(s), nil
	case string:
		return []byte(s), nil
	default:
		raw, err := json.Marshal(s)
		if err != nil {
			return nil, fmt.Errorf("marshal settings: %w", err)
		}
		return raw, nil
	}
}
