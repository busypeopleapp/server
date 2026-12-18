package gotenberg

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/settings"
)

// Settings reads the instance settings.
type Settings interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
	GetDuration(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (time.Duration, error)
}
