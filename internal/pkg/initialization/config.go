package initialization

import "busypeople.tech/server/pkg/config"

// Config is the configuration of an unattended initialization, read from
// the INIT_* environment variables.
type Config struct {
	// Settings is a JSON object of instance settings to write while they
	// are unset, by full key (`category.key`, as the settings API names
	// them). Set, the initialization runs without prompts.
	Settings string `env:"SETTINGS"`
	// AdminEmail, in an unattended initialization, creates an instance
	// admin without a password and mails them a recovery link, unless an
	// instance admin exists.
	AdminEmail string `env:"ADMIN_EMAIL" validate:"omitempty,email"`
	// Storage, in an unattended initialization, is the S3 storage to create
	// and make the default while the instance has no default storage: a
	// JSON object as `POST /storages/s3` takes it, `name` and `settings`.
	Storage string `env:"STORAGE"`
	// CallsNodes is a JSON array of the SFU and TURN servers of the calls to
	// register while they are missing, each with the key it is given. Set,
	// the initialization runs without prompts.
	CallsNodes string `env:"CALLS_NODES"`
}

// newConfig reads the INIT_* environment variables.
func newConfig() (Config, error) {
	return config.Parse[Config]("INIT")
}
