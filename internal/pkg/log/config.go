package log

// Config is the logging configuration.
type Config struct {
	// Log level: "debug", "info", "warn", "error"
	Level string `env:"LEVEL" envDefault:"info" validate:"oneof=debug info warn error"`
	// Use production configuration (json and sampling)
	Production bool `env:"PRODUCTION" envDefault:"false"`
}
