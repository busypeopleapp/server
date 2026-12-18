package settings

import (
	"context"
)

// GetString retrieves a string setting from the settings.
func (i *Instance) GetString(ctx context.Context, category, key Key, forceRefresh ...bool) (string, error) {
	return i.getCached(ctx, category, key, forceRefresh...)
}

func parseString(v string) (any, error) {
	return v, nil
}
