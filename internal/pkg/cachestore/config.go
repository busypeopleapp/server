package cachestore

// Config holds redis configuration for caching.
type Config struct {
	Enabled           bool   `env:"ENABLED"`
	Address           string `env:"ADDRESS"            envDefault:"127.0.0.1:6379" validate:"hostname_port"`
	DB                int    `env:"DB"                 envDefault:"0"              validate:"min=0,max=16"`
	Prefix            string `env:"PREFIX"`
	HeartBeatInterval uint16 `env:"HEARTBEAT_INTERVAL" envDefault:"5"              validate:"max=3600"`
}
