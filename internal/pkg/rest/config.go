package rest

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/middlewares/timeout"
)

// Config holds the REST server configuration.
type Config struct {
	BindAddress     string `env:"ADDR"       envDefault:":8000"`
	PublicURL       string `env:"PUBLIC_URL" envDefault:"http://localhost:8000"`
	EnableProfiling bool   `env:"PROFILING"  envDefault:"false"`

	// TrustedProxies are the proxies whose X-Forwarded-For gives the client
	// address: comma-separated IPs or CIDRs. Empty, the header is ignored.
	TrustedProxies remoteaddr.Proxies `env:"TRUSTED_PROXIES"`

	RateLimit ratelimit.Config `envPrefix:"RATELIMIT_"`
	Timeout   timeout.Config   `envPrefix:"TIMEOUT_"`
}
