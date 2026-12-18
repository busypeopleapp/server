package turn

import (
	"busypeople.tech/server/pkg/config"
)

// Config is the configuration of the STUN/TURN server. The secret of
// credentials comes from the instance setting calls.turn_secret.
type Config struct {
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
}

func newConfig() (Config, error) {
	return config.Parse[Config]("TURN")
}
