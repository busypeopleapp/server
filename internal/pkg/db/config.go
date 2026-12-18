package db

// Config is the database configuration.
type Config struct {
	Read  ConnConfig `envPrefix:"READ_"`
	Write ConnConfig `envPrefix:"WRITE_"`
}

// ConnConfig is a database connection configuration.
type ConnConfig struct {
	ConnectionTimeout     int32  `env:"CONNECTION_TIMEOUT"       envDefault:"5000"                                                                                                        validate:"min=10,max=60000"`
	DSN                   string `env:"DSN"                      envDefault:"host=localhost user=busypeople password=busypeople dbname=busypeople port=5432 sslmode=disable TimeZone=UTC"`
	MaxConnections        int32  `env:"MAX_CONNECTIONS"          envDefault:"10"                                                                                                          validate:"min=1,max=1000"`
	MaxConnectionLifetime int32  `env:"MAX_CONNECTIONS_LIFETIME" envDefault:"3600000"                                                                                                     validate:"min=1000,max=86400000"`
}
