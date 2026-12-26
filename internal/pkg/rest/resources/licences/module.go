// Package licences lists the third-party packages the server ships, with
// their licence texts.
package licences

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/licences"
	"busypeople.tech/server/internal/pkg/rest"
)

const (
	// ResourceID is the REST resource identifier for licences.
	ResourceID = "licences"
)

// Module is the fx module for the licences resource.
var Module = fx.Module("rest/routes/licences",
	fx.Provide(newFromBuild),
	fx.Invoke(registerRoutes),
)

// Resources holds the response of the licences route, the same for the
// life of the process.
type Resources struct {
	body       []byte
	compressed []byte
	etag       string
}

// New prepares the response listing packages, in their order: its JSON,
// the same compressed, and its ETag.
func New(list []licences.Licence) (*Resources, error) {
	body, err := json.Marshal(getListOutput(list))
	if err != nil {
		return nil, fmt.Errorf("failed to encode the licences: %w", err)
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, fmt.Errorf("failed to compress the licences: %w", err)
	}
	if _, err = zw.Write(body); err != nil {
		return nil, fmt.Errorf("failed to compress the licences: %w", err)
	}
	if err = zw.Close(); err != nil {
		return nil, fmt.Errorf("failed to compress the licences: %w", err)
	}
	sum := sha256.Sum256(body)
	return &Resources{
		body:       body,
		compressed: buf.Bytes(),
		// Weak: the same whether the response is compressed or not.
		etag: `W/"` + hex.EncodeToString(sum[:16]) + `"`,
	}, nil
}

// newFromBuild lists what the binary was built with.
func newFromBuild() (*Resources, error) {
	list, err := licences.All()
	if err != nil {
		return nil, err
	}
	return New(list)
}

// registerRoutes registers the licences routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetRoute(server)
}
