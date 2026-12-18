package healthsettings

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/settings"
)

// Settings is the subset of the settings handler used by the health settings.
type Settings interface {
	GetDuration(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (time.Duration, error)
	GetUint8(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint8, error)
}
