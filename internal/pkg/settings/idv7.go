package settings

import (
	"context"
	"fmt"

	"busypeople.tech/server/pkg/types"
)

const (
	// NullIDStr is the string representation of a null UUID value.
	NullIDStr = "null"
)

// GetIDV7 retrieves a UUID setting from the settings.
func (i *Instance) GetIDV7(ctx context.Context, category, key Key, forceRefresh ...bool) (types.IDV7, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return types.IDV7{}, err
	}
	vv, err := types.NewIDV7(v)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("invalid UUID value: %s: %w", v, err)
	}
	return vv, nil
}

// GetNullIDV7 retrieves a busypeople.tech/server/pkg/types/types.IDV7 setting from the settings.
func (i *Instance) GetNullIDV7(ctx context.Context, category, key Key, forceRefresh ...bool) (types.NullIDV7, error) {
	v, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return types.NullIDV7{}, err
	}
	if v == NullIDStr || v == "" {
		return types.NullIDV7{}, nil
	}
	return types.NewNullIDV7(&v)
}

func parseIDV7(str string) (any, error) {
	vv, err := types.NewIDV7(str)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("invalid UUID value: %s: %w", str, err)
	}
	return vv, nil
}

func parseNullIDV7(str string) (any, error) {
	if str == NullIDStr || str == "" {
		return types.NullIDV7{}, nil
	}
	return types.NewNullIDV7(&str)
}
