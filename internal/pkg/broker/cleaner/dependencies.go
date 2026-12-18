package cleaner

import (
	"context"

	"busypeople.tech/server/internal/pkg/settings"
)

// Settings is the subset of the settings handler used by the outbox cleaner.
type Settings interface {
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
}
