package turn

import (
	"fmt"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/pkg/config"
)

// Config is the configuration of the STUN/TURN server. The rest comes from
// the API, once connected: the keys of the credentials and the metrics
// settings.
type Config struct {
	// ControlURL is the API's public address, and ControlKey the key the API
	// gave for this node. Both are required.
	ControlURL string `env:"CONTROL_URL" validate:"omitempty,url"`
	ControlKey string `env:"CONTROL_KEY"`
	// MetricsListen replaces, for this node, the address of the metrics
	// server given by the instance setting metrics.turn_listen.
	MetricsListen string `env:"METRICS_LISTEN"`
	// Listen is where STUN and TURN are served, on UDP and TCP both.
	Listen string `env:"LISTEN" envDefault:":3478"`
	// TLSListen is where TURN over TLS (turns:) is served, when TLSCertFile
	// is set.
	TLSListen string `env:"TLS_LISTEN" envDefault:":5349"`
	// TLSCertFile and TLSKeyFile are the PEM certificate (with its chain)
	// and key of TURN over TLS; none without them. Read again when they
	// change on disk.
	TLSCertFile string `env:"TLS_CERT_FILE" validate:"required_with=TLSKeyFile"`
	TLSKeyFile  string `env:"TLS_KEY_FILE"  validate:"required_with=TLSCertFile"`
	// PublicIP is the address relays are announced at: the host's public
	// address.
	PublicIP string `env:"PUBLIC_IP" validate:"required,ip"`
	// RelayAddress is the local address relays listen on.
	RelayAddress string `env:"RELAY_ADDRESS" envDefault:"0.0.0.0" validate:"ip"`
	// RelayPortMin and RelayPortMax bound the ports of relays.
	RelayPortMin uint16 `env:"RELAY_PORT_MIN" envDefault:"51000" validate:"min=1024"`
	RelayPortMax uint16 `env:"RELAY_PORT_MAX" envDefault:"51999" validate:"gtefield=RelayPortMin"`
	// Realm is the TURN realm.
	Realm string `env:"REALM" envDefault:"busypeople" validate:"required"`
	// AllowedPeers are the private ranges (CIDR) relays may reach anyway:
	// loopback, private, link-local and other special addresses are
	// refused otherwise.
	AllowedPeers []string `env:"ALLOWED_PEERS" validate:"dive,cidr"`
	// UserAllocations caps the relays a user holds at once.
	UserAllocations int `env:"USER_ALLOCATIONS" envDefault:"10" validate:"min=1"`
	// Control are the delays of the control channel. Not read from the
	// environment: the defaults unless set otherwise (tests).
	Control callcontrol.Timings
}

func newConfig() (Config, error) {
	cfg, err := config.Parse[Config]("TURN")
	if err != nil {
		return Config{}, err
	}
	if cfg.ControlURL == "" || cfg.ControlKey == "" {
		return Config{}, fmt.Errorf(
			"%w: TURN_CONTROL_URL (the API's public address) and TURN_CONTROL_KEY (the key of this call node) are required",
			config.ErrValidation,
		)
	}
	cfg.Control = callcontrol.DefaultTimings()
	return cfg, nil
}
