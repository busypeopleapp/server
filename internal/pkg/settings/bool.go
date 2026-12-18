package settings

import (
	"context"
	"fmt"
	"strconv"
)

// GetBool retrieves a boolean setting from the settings.
func (i *Instance) GetBool(ctx context.Context, category, key Key, forceRefresh ...bool) (bool, error) {
	str, err := i.getCached(ctx, category, key, forceRefresh...)
	if err != nil {
		return false, err
	}
	res, err := strconv.ParseBool(str)
	if err != nil {
		return false, fmt.Errorf("failed to parse boolean setting %s: %w", key, err)
	}
	return res, nil
}

func parseBool(str string) (any, error) {
	res, err := strconv.ParseBool(str)
	if err != nil {
		return false, fmt.Errorf("failed to parse boolean value: %w", err)
	}
	return res, nil
}
