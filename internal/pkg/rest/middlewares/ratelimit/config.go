package ratelimit

// Config holds the REST server rate limit configuration.
type Config struct {
	Enabled       bool   `env:"ENABLED"       envDefault:"false"`
	Anonymous     uint32 `env:"ANONYMOUS"     envDefault:"600"`
	Authenticated uint32 `env:"AUTHENTICATED" envDefault:"600"`
}
