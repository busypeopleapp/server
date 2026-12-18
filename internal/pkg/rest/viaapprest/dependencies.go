package viaapprest

import (
	"context"

	"busypeople.tech/server/pkg/types"
)

// Logos gives the hashes of the logos of OAuth clients, which version their
// URLs.
type Logos interface {
	LogoHashes(ctx context.Context, clients []types.IDV7) (map[types.IDV7]string, error)
}
