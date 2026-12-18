package timeout

import (
	"time"
)

// Config holds the REST server timeout configuration.
type Config struct {
	ReadDefault time.Duration `env:"READ"       envDefault:"10s" validate:"min=1ms,max=1h"`
	Default     time.Duration `env:"DEFAULT"    envDefault:"30s" validate:"min=1ms,max=1h,gtecsfield=ReadDefault"`
	Headers     time.Duration `env:"HEADERS"    envDefault:"5s"  validate:"min=1s,max=1h,ltecsfield=ReadDefault"`
	KeepAlive   time.Duration `env:"KEEP_ALIVE" envDefault:"1m"  validate:"min=1s,max=1h"`
}
