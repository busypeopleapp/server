package adminlogs

// Config is the adminlogs configuration.
type Config struct {
	RetentionDays uint16 `env:"RETENTION_DAYS" envDefault:"90" validate:"min=1,max=3650"`
}
