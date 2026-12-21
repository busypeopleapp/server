package appversion

import (
	"context"

	"busypeople.tech/server/internal/pkg/appversions"
)

// Checker tells whether the app a request comes from is older than the
// minimum version of its kind.
type Checker interface {
	Check(ctx context.Context, header string) (appversions.Refusal, bool)
}
