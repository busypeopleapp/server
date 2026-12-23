package changes

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/settings"
)

// Broker is the subset of the broker the changes are recorded from.
type Broker interface {
	SetRecorder(r broker.Recorder)
}

// Settings is the subset of the settings handler used by the changes.
type Settings interface {
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
}
