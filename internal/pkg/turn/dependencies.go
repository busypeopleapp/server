package turn

import (
	"context"

	"busypeople.tech/server/internal/pkg/settings"
)

// Settings reads the secret of TURN credentials (calls.turn_secret).
type Settings interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}
