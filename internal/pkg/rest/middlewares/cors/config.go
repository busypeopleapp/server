package cors

// Config holds the CORS middleware configuration.
type Config struct {
	// List of allowed CORS origins, comma separated, wildcard allowed.
	AllowedOrigins []string `env:"ORIGINS" envDefault:""`
	Debug          bool     `env:"DEBUG"`
	MaxAge         uint16   `env:"MAX_AGE" envDefault:"300" validate:"min=1,max=600"`
}
