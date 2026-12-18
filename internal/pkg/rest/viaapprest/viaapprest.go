// Package viaapprest gives REST resources (and the MCP server) the outputs
// of the AI apps content was written with (package viaapp): the
// ViaAppOutput schema, with the current URL of the app's logo. See
// README.md.
package viaapprest

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// LogoCacheTTL is how long the hash of an app's logo is kept in memory: a
// new logo shows in outputs after this at most.
const LogoCacheTTL = time.Minute

// Module is the fx module of the outputs of AI apps.
var Module = fx.Module("rest/viaapprest",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*oauth.Instance)),
	)),
)

// Resolver builds the outputs of the AI apps content was written with.
type Resolver struct {
	logos     Logos
	publicURL string
	logger    *zap.Logger

	mu     sync.Mutex
	hashes map[types.IDV7]cachedHash
}

// New creates a resolver. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(logos Logos, cfg rest.Config, logger *zap.Logger) *Resolver {
	return &Resolver{
		logos:     logos,
		publicURL: strings.TrimSuffix(cfg.PublicURL, "/"),
		logger:    log.ComponentLogger(logger, "rest", "viaapprest"),
		hashes:    map[types.IDV7]cachedHash{},
	}
}

// Mark is the mark of the writes made with a client: its name, and its
// logo's URL from the hash given (none when empty).
func (r *Resolver) Mark(client types.IDV7, name, logoHash string) viaapp.Mark {
	m := viaapp.Mark{App: new(client), Name: name}
	if logoHash != "" {
		m.LogoURI = new(ClientLogoURI(r.publicURL, client, logoHash))
	}
	return m
}

// Outputs are the outputs of marks, in their order (nil for none), their
// logos read at once.
func (r *Resolver) Outputs(ctx context.Context, marks ...*viaapp.Mark) []*ViaAppOutput {
	clients := make([]types.IDV7, 0, len(marks))
	for _, m := range marks {
		if m != nil && m.App != nil && !slices.Contains(clients, *m.App) {
			clients = append(clients, *m.App)
		}
	}
	hashes := r.logoHashes(ctx, clients)
	out := make([]*ViaAppOutput, len(marks))
	for k, m := range marks {
		if m == nil {
			continue
		}
		o := &ViaAppOutput{ID: m.App, Name: m.Name}
		if m.App != nil {
			if hash := hashes[*m.App]; hash != "" {
				o.LogoURI = new(ClientLogoURI(r.publicURL, *m.App, hash))
			}
		}
		out[k] = o
	}
	return out
}

// cachedHash is the hash of a client's logo, empty without one, and when it
// was read.
type cachedHash struct {
	hash   string
	readAt time.Time
}

// logoHashes are the hashes of the logos of clients, from the cache or read
// at once. A failed read leaves the logos out.
func (r *Resolver) logoHashes(ctx context.Context, clients []types.IDV7) map[types.IDV7]string {
	out := make(map[types.IDV7]string, len(clients))
	if len(clients) == 0 {
		return out
	}
	now := time.Now()
	var missing []types.IDV7
	r.mu.Lock()
	for _, c := range clients {
		if h, ok := r.hashes[c]; ok && now.Sub(h.readAt) < LogoCacheTTL {
			out[c] = h.hash
		} else {
			missing = append(missing, c)
		}
	}
	r.mu.Unlock()
	if len(missing) == 0 {
		return out
	}
	read, err := r.logos.LogoHashes(ctx, missing)
	if err != nil {
		r.logger.Warn("failed to read the logos of AI apps", zap.Error(err))
		return out
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, h := range r.hashes {
		if now.Sub(h.readAt) >= LogoCacheTTL {
			delete(r.hashes, k)
		}
	}
	for _, c := range missing {
		out[c] = read[c]
		r.hashes[c] = cachedHash{hash: read[c], readAt: now}
	}
	return out
}
