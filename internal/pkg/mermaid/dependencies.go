package mermaid

import (
	"context"

	"busypeople.tech/server/internal/pkg/settings"
)

// Settings reads the instance settings.
type Settings interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}
